package main

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
)

const mapped = `<script type="importmap">{ "imports": { "three": "https://cdn.example/three.module.js", "three/addons/": "https://cdn.example/jsm/" } }</script>`

// A page's models are caught by the very loader it uses itself, before its own modules and after its import map.
func TestAPagesModelsAreCaughtAsTheyLoad(t *testing.T) {
	hook := func(three, loader string) string {
		return `<script type="module">import * as THREE from "` + three + `"; import { GLTFLoader } from "` + loader + `"; import * as c3d from "./c3d-sizes.js"; window.__chimeraTools?.models(c3d, THREE, GLTFLoader);</script>`
	}
	const plain, script = "three/addons/loaders/GLTFLoader.js", `<script type="module">`
	for what, c := range map[string]struct{ before, after, hook string }{
		"the kit of /atmosphere": {`<!doctype html><html><head>` + mapped, `<script src="air-kit.js"></script>` + script + `import * as THREE from "three"; const { glb } = await airKit(THREE);</script>`, hook("three", plain)},
		"its own loader": {`<!doctype html><html><head>` + mapped, script + `import * as THREE from 'three'; import { GLTFLoader } from 'three/examples/jsm/loaders/GLTFLoader.js';</script>`,
			hook("three", "three/examples/jsm/loaders/GLTFLoader.js")},
		"WebGPU":   {`<!doctype html>` + mapped, script + `import * as THREE from "three/webgpu"; new GLTFLoader().load("a.glb")</script>`, hook("three/webgpu", plain)},
		"two maps": {`<!doctype html>` + mapped + `<p>` + mapped, script + `load("a.glb")</script>`, hook("three", plain)},
		"no map, by their addresses": {`<!doctype html><html><head><title>x</title></head><body>`, script + `import * as THREE from "https://esm.sh/three@0.170.0"; import { GLTFLoader } from "https://esm.sh/three@0.170.0/examples/jsm/loaders/GLTFLoader.js";</script>`,
			hook("https://esm.sh/three@0.170.0", "https://esm.sh/three@0.170.0/examples/jsm/loaders/GLTFLoader.js")},
		"no map, and jsDelivr": {`<!doctype html>`, script + `import * as THREE from "https://cdn.jsdelivr.net/npm/three@0.170.0/build/three.module.min.js"; import { GLTFLoader } from "https://cdn.jsdelivr.net/npm/three@0.170.0/examples/jsm/loaders/GLTFLoader.js";</script>`,
			hook("https://cdn.jsdelivr.net/npm/three@0.170.0/build/three.module.min.js", "https://cdn.jsdelivr.net/npm/three@0.170.0/examples/jsm/loaders/GLTFLoader.js")},
		"no 3D models":                 {`<!doctype html>` + mapped, script + `import * as THREE from "three"; new THREE.BoxGeometry()</script>`, ""},
		"no name a module knows":       {`<!doctype html>`, `<script src="three.min.js"></script><script src="GLTFLoader.js"></script><script>new THREE.GLTFLoader().load("a.glb")</script>`, ""},
		"a viewer that brings its own": {`<!doctype html>`, `<script type="module" src="https://cdn.example/model-viewer.min.js"></script><model-viewer src="a.glb"></model-viewer>`, ""},
		"no page of 3D to begin with":  {`<!doctype html><canvas></canvas>`, `<script>draw()</script>`, ""},
	} {
		want := firstInHead(c.before, "<script>"+pageToolsJS+"</script>") + c.hook + c.after
		if got := withPageTools(c.before + c.after); got != want {
			t.Errorf("%s:\n%s\nwant\n%s", what, strings.ReplaceAll(got, pageToolsJS, "…"), strings.ReplaceAll(want, pageToolsJS, "…"))
		}
	}
	if strings.Contains(strings.ToLower(pageToolsJS), "</script") {
		t.Error("the script would end itself in a page")
	}
}

// Only a chat's own frame gets that script: a page opened by itself, or seen by a check, is as it was written.
func TestOnlyAChatsFrameGetsTheTabsScript(t *testing.T) {
	a := NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:1")
	a.skills.installBuiltins()
	mac, onPhone := httptest.NewServer(a.routes()), httptest.NewServer(a.phones.guard(a.handler()))
	defer mac.Close()
	defer onPhone.Close()
	page, dir := "<!doctype html><html><head><title>Run</title></head><body><canvas></canvas></body></html>", t.TempDir()
	for name, body := range map[string]string{"two.html": page, "game.js": "go()", "looks.js": "window.fxLooks = { mine: {} };"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	at, bare := "/preview/"+a.previews.add(page, dir)+"/", "/preview/"+a.previews.add(page, "")+"/"
	inside := func(name string) string {
		b, err := os.ReadFile(filepath.Join("skills", "fx", "assets", name))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	for _, c := range []struct {
		what, path, want string
		phone            bool
		code             int
	}{
		{"by itself", at, page, false, 200},
		{"in a chat", at + "?in=chat", withPageTools(page), false, 200},
		{"in a chat on a phone", at + "?in=chat", withPhoneScript(withPageTools(page)), true, 200},
		{"by itself on a phone", at, withPhoneScript(page), true, 200},
		{"a page of the folder", at + "two.html", page, false, 200},
		{"a page of the folder, in a chat", at + "two.html?in=chat", withPageTools(page), false, 200},
		{"its script, in a chat", at + "game.js?in=chat", "go()", false, 200},
		{"the folder's own looks", at + "looks.js", "window.fxLooks = { mine: {} };", false, 200},
		{"what isn't in the folder, from the skill", at + "fx.js", inside("fx.js"), false, 200},
		{"without a folder", bare + "looks.js", inside("looks.js"), false, 200},
		{"without a folder, from further down", bare + "game/fx.js", inside("fx.js"), false, 200},
		{"the sizes' file", bare + "c3d-sizes.js", string(c3dSizesJS), false, 200},
		{"nobody's file", at + "nothing.js", "not found\n", false, 404},
		{"nobody's file, without a folder", bare + "nothing.js", "This chat has no folder, so the page's files can't be found.\n", false, 404},
		{"a skill's file that doesn't belong beside a page", at + "SKILL.md", "not found\n", false, 404},
		{"a model from a skill's own scene", at + "demo.glb", "not found\n", false, 404},
	} {
		srv, ua := mac, "Mac"
		if c.phone {
			srv, ua = onPhone, iPhoneUA
		}
		code, body, h := newPhoneClient(t, srv.URL, ua).do("GET", c.path, "", false)
		if code != c.code || body != c.want {
			t.Errorf("%s: %d, %d bytes, want %d and %d bytes", c.what, code, len(body), c.code, len(c.want))
		}
		if !strings.Contains(h.Get("Content-Security-Policy"), "sandbox") || h.Get("Access-Control-Allow-Origin") != "*" {
			t.Errorf("%s: %v", c.what, h)
		}
		if code == 200 && strings.Contains(c.path, ".js") && !strings.Contains(h.Get("Content-Type"), "javascript") {
			t.Errorf("%s is served as %q, and a module has to be a script", c.what, h.Get("Content-Type"))
		}
	}
	for path, want := range map[string]string{"/model-viewer": string(viewer3dHTML), "/model-viewer?in=chat": firstInHead(string(viewer3dHTML), "<script>"+pageToolsJS+"</script>")} {
		if code, body, _ := newPhoneClient(t, mac.URL, "Mac").do("GET", path, "", false); code != 200 || body != want || strings.Contains(body, "c3d-sizes") != strings.Contains(want, "c3d-sizes") {
			t.Errorf("%s: %d, %d bytes, want %d", path, code, len(body), len(want))
		}
	}
}

// The sizes set by hand are a small block of the page, after its import map: said once, in order, and gone when all is as it was.
func TestSizesAreKeptInAPage(t *testing.T) {
	const rest = "\n<script src=\"air-kit.js\"></script>\n<script type=\"module\">glb(\"assets/chapel.glb\")</script>\n"
	page := "<!doctype html><html><head>\n" + mapped + rest
	with := func(said string) string {
		return "<!doctype html><html><head>\n" + mapped + `
<script type="module" id="c3d-sizes">
// The sizes of the 3D models, set by hand in Chimera (C3D assets, over the preview). 1 is as the page has it, 1.25 a quarter larger.
import * as THREE from "three"; import { GLTFLoader } from "three/addons/loaders/GLTFLoader.js"; import { sizes } from "./c3d-sizes.js";
sizes(THREE, GLTFLoader, { ` + said + ` });
</script>` + rest
	}
	was := page
	for _, c := range []struct {
		sizes map[string]float64
		want  string
	}{
		{map[string]float64{"chapel": 1.25}, with(`"chapel": 1.25`)},
		{map[string]float64{"old well": .8, "chapel": 1.23456, "cat": 1, "a": 1.0004}, with(`"chapel": 1.235, "old well": 0.8`)},
		{map[string]float64{`it's </script> "x"`: 2}, with(`"it's \u003c/script\u003e \"x\"": 2`)},
		{map[string]float64{"chapel": 1}, page},
		{map[string]float64{"chapel": 4}, with(`"chapel": 4`)},
		{map[string]float64{}, page},
	} {
		got, err := pageWithSizes(was, c.sizes)
		if err != nil || got != c.want {
			t.Fatalf("%v: %v\n%s\nwant\n%s", c.sizes, err, got, c.want)
		}
		was = got
	}
	for what, c := range map[string]struct {
		page  string
		sizes map[string]float64
		want  string
	}{
		"too small":            {page, map[string]float64{"chapel": 0}, "no size"},
		"too large":            {page, map[string]float64{"chapel": 101}, "no size"},
		"a name without end":   {page, map[string]float64{strings.Repeat("a", 201): 2}, "no size"},
		"no way to reach them": {`<script src="three.min.js"></script><script>load("a.glb")</script>`, map[string]float64{"a": 2}, "a way of its own"},
	} {
		if got, err := pageWithSizes(c.page, c.sizes); err == nil || !strings.Contains(err.Error(), c.want) || got != "" {
			t.Errorf("%s: %v, %q", what, err, got)
		}
	}
	if got, err := pageWithSizes("<canvas></canvas>", map[string]float64{"a": 1}); err != nil || got != "<canvas></canvas>" {
		t.Errorf("nothing to keep: %v, %q", err, got)
	}
}

// A look set by hand is a line of its own right before </body>, after what the page does by itself; the files it needs come with it.
func TestALookIsKeptInAPage(t *testing.T) {
	const files = "<script src=\"looks.js\"></script>\n<script src=\"fx.js\"></script>\n"
	call := func(said string) string {
		return `<script id="page-look">fx({ ` + said + " }); // the look set by hand in Chimera (Effects, over the preview)</script>\n"
	}
	const top, end = "<!doctype html><html><body>\n<canvas></canvas><script>const s = '</body>'; go()</script>\n", "</body>\n</html>\n"
	page, made := top+end, top+files+"<script>fx({ look: \"Film\" });</script>\n"+end // the second: with /fx
	type look = map[string]any
	for _, c := range []struct {
		what, page string
		look       look
		want       string
	}{
		{"a look", page, look{"look": "ASCII"}, top + files + call(`look: "ASCII", panel: false`) + end},
		{"another in its place", top + files + call(`look: "ASCII", panel: false`) + end, look{"look": "VHS", "grain": .4, "glow": 0.123456, "palette": "own"}, top + files + call(`look: "VHS", glow: 0.123, grain: 0.4, palette: "own", panel: false`) + end},
		{"none any more", top + files + call(`look: "VHS", panel: false`) + end, look{}, page},
		{"none, by its name", top + files + call(`look: "VHS", panel: false`) + end, look{"look": "none"}, page},
		{"no look, and numbers of one's own", page, look{"look": "none", "sepia": 0., "contrast": -.2}, top + files + call(`look: "none", contrast: -0.2, sepia: 0, panel: false`) + end},
		{"over the page's own", made, look{"look": "Noir"}, top + files + "<script>fx({ look: \"Film\" });</script>\n" + call(`look: "Noir"`) + end},
		{"none, over the page's own", made, look{}, top + files + "<script>fx({ look: \"Film\" });</script>\n" + call(`look: "none"`) + end},
		{"words that would end the script", page, look{"look": "</script>", "signs": " </script>"}, top + files + call(`look: "\u003c/script\u003e", signs: " \u003c/script\u003e", panel: false`) + end},
		{"a page without an end", "<canvas></canvas>\n", look{"look": "Film"}, "<canvas></canvas>\n" + files + call(`look: "Film", panel: false`)},
		{"one that has a file already", "<canvas></canvas><script src='./looks.js'></script></HTML>", look{"look": "Film"}, "<canvas></canvas><script src='./looks.js'></script><script src=\"fx.js\"></script>\n" + call(`look: "Film", panel: false`) + "</HTML>"},
	} {
		if got, err := pageWithLook(c.page, c.look); err != nil || got != c.want {
			t.Errorf("%s: %v\n%s\nwant\n%s", c.what, err, got, c.want)
		}
	}
	for _, bad := range []look{{"look": "Film", "a b": 1.}, {"look": "Film", "x});alert(1": 1.}, {"look": "Film", "grain": true}, {"look": "Film", "grain": 1e9}, {"look": "Film", "signs": strings.Repeat("x", 401)}, {"look": "Film", "lut": []any{}}} {
		if got, err := pageWithLook(page, bad); err == nil || got != "" {
			t.Errorf("%v is kept: %q", bad, got)
		}
	}
}

// What the tabs ask for: a page changed as a reply has it, or in its file, and what it needs beside it; never a file of someone's own.
func TestThePageChangesByHand(t *testing.T) {
	a, srv, sess, folder := chatServer(t)
	a.skills.installBuiltins()
	const page = "<!doctype html><html><head>" + mapped + "</head><body><script type=\"module\">load(\"assets/chapel.glb\")</script></body></html>"
	change := func(body map[string]any) (int, string, bool) {
		t.Helper()
		code, _, b := call(t, srv, "POST", "/api/sessions/"+sess.ID+"/page-change", body, true)
		var r struct {
			HTML, Error string
			Changed     bool
		}
		_ = json.Unmarshal(b, &r)
		return code, r.HTML + r.Error, r.Changed
	}
	has := func(rel string) string { b, _ := os.ReadFile(filepath.Join(folder, rel)); return string(b) }
	put := func(rel, body string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(filepath.Join(folder, rel)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(folder, rel), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// As a reply has it.
	code, html, changed := change(map[string]any{"html": page, "sizes": map[string]any{"chapel": 1.5}})
	if want, _ := pageWithSizes(page, map[string]float64{"chapel": 1.5}); code != 200 || html != want || !changed || has("c3d-sizes.js") != string(c3dSizesJS) || has("fx.js") != "" {
		t.Fatalf("sizes: %d %v\n%s", code, changed, html)
	}
	if code, again, changed := change(map[string]any{"html": html}); code != 200 || again != html || changed {
		t.Errorf("nothing asked: %d %v\n%s", code, changed, again)
	}
	// A look alone brings nothing for sizes along.
	os.Remove(filepath.Join(folder, "c3d-sizes.js"))
	if code, _, _ := change(map[string]any{"html": page, "look": map[string]any{"look": "Film"}}); code != 200 || has("fx.js") == "" || has("c3d-sizes.js") != "" {
		t.Errorf("a look alone: %d, %d bytes", code, len(has("c3d-sizes.js")))
	}
	code, both, _ := change(map[string]any{"html": html, "look": map[string]any{"look": "Stars"}})
	if want, _ := pageWithLook(html, map[string]any{"look": "Stars"}); code != 200 || both != want || has("fx.js") == "" || !asItWasPut([]byte(has("looks.js"))) {
		t.Errorf("a look: %d\n%s", code, both)
	}
	if code, back, changed := change(map[string]any{"html": both, "look": map[string]any{}, "sizes": map[string]any{}}); code != 200 || back != page || !changed {
		t.Errorf("all as it was: %d %v\n%s", code, changed, back)
	}
	// In its file, further down in the folder: what it needs lies beside it there.
	put("game/index.html", page)
	if code, got, changed := change(map[string]any{"path": "game/index.html", "look": map[string]any{"look": "Film"}, "sizes": map[string]any{"chapel": .5}}); code != 200 || !changed || has("game/index.html") != got || !strings.Contains(got, `"chapel": 0.5`) || !strings.Contains(got, `look: "Film"`) ||
		has("game/fx.js") == "" || has("game/c3d-sizes.js") == "" {
		t.Errorf("a file: %d %v\n%s", code, changed, got)
	}
	// What can't be done leaves everything as it is.
	old := has("game/index.html")
	for what, c := range map[string]struct {
		body map[string]any
		code int
		says string
	}{
		"neither a page nor a file": {map[string]any{"look": map[string]any{}}, 400, "bad request"},
		"both":                      {map[string]any{"html": page, "path": "game/index.html"}, 400, "bad request"},
		"no page":                   {map[string]any{"path": "assets/logo.svg", "look": map[string]any{}}, 409, "isn't in this chat's folder"},
		"out of the folder":         {map[string]any{"path": "../x.html", "look": map[string]any{}}, 409, "isn't in this chat's folder"},
		"no such file":              {map[string]any{"path": "game/two.html", "look": map[string]any{}}, 409, "isn't in this chat's folder"},
		"no such setting":           {map[string]any{"path": "game/index.html", "look": map[string]any{"look": "Film", "a-b": 1}}, 409, "no setting"},
		"no such size":              {map[string]any{"path": "game/index.html", "sizes": map[string]any{"chapel": -1}}, 409, "no size"},
	} {
		if code, says, _ := change(c.body); code != c.code || !strings.Contains(says, c.says) || has("game/index.html") != old {
			t.Errorf("%s: %d %s", what, code, says)
		}
	}
	// Files of their own by those names stay. A looks.js they changed does too, and then only its looks can be kept.
	put("c3d-sizes.js", "// mine\n")
	if code, says, _ := change(map[string]any{"html": page, "sizes": map[string]any{"chapel": 2}}); code != 409 || !strings.Contains(says, "of its own") || has("c3d-sizes.js") != "// mine\n" {
		t.Errorf("their own file: %d %s", code, says)
	}
	put("c3d-sizes.js", strings.SplitAfter(string(c3dSizesJS), "\n")[0]+"// an older one\n")
	if code, _, _ := change(map[string]any{"html": page, "sizes": map[string]any{"chapel": 2}}); code != 200 || has("c3d-sizes.js") != string(c3dSizesJS) {
		t.Errorf("an older one isn't brought up to date: %d", code)
	}
	put("looks.js", `window.fxLooks = { "My night": { exposure: -1 } };`)
	for name, want := range map[string]int{"My night": 200, "Stars": 409, "none": 200} {
		if code, says, _ := change(map[string]any{"html": page, "look": map[string]any{"look": name, "glow": .1}}); code != want || (want == 409 && !strings.Contains(says, `no look "Stars"`)) || !strings.Contains(has("looks.js"), "My night") {
			t.Errorf("%s with looks of their own: %d %s", name, code, says)
		}
	}
	// Its preview is the same one after fifty changes, and the others are still there.
	show := func(html, instead string) string {
		t.Helper()
		var r struct{ URL string }
		if code, _, b := call(t, srv, "POST", "/api/preview", map[string]any{"session_id": sess.ID, "html": html, "instead": instead}, true); code != 200 || json.Unmarshal(b, &r) != nil {
			t.Fatalf("a preview: %d %s", code, b)
		}
		return r.URL
	}
	shown := func(url string) string { _, _, b := call(t, srv, "GET", url, nil, false); return string(b) }
	older, at := show("older", ""), show(page, "")
	for i := range 50 {
		if again := show(fmt.Sprintf("%s<!-- %d -->", page, i), at); again != at {
			t.Fatalf("change %d has another address: %s, not %s", i, again, at)
		}
	}
	if shown(older) != "older" || shown(at) != page+"<!-- 49 -->" {
		t.Errorf("after fifty changes: %q and %q", shown(older), shown(at))
	}
	inFolder := "/preview/" + a.previews.addFile("game/index.html", folder) + "/"
	for _, gone := range []string{"/preview/nothing/", "/preview/", inFolder} { // one that's gone, and one that isn't a reply's page, are left alone
		if again := show("new", gone); again == gone || again == at || shown(again) != "new" {
			t.Errorf("instead of %s: %s", gone, again)
		}
	}
	if shown(inFolder+"game/index.html") != has("game/index.html") {
		t.Error("the page in the folder was replaced")
	}
	// Save to folder brings them along, too.
	for _, f := range []string{"fx.js", "looks.js", "c3d-sizes.js"} {
		os.Remove(filepath.Join(folder, f))
	}
	if code, _, b := call(t, srv, "POST", "/api/sessions/"+sess.ID+"/save-page", map[string]any{"name": "index.html", "html": both}, true); code != 200 || has("fx.js") == "" || has("looks.js") == "" || has("c3d-sizes.js") == "" {
		t.Errorf("saved into the folder: %d %s", code, b)
	}
	// The effects' code, for a page that hasn't got it; and what's said when the skill is gone.
	var fx struct{ Code []string }
	if code, _, b := call(t, srv, "GET", "/api/effects", nil, true); code != 200 || json.Unmarshal(b, &fx) != nil || len(fx.Code) != 2 || !strings.Contains(fx.Code[0], "window.fxLooks = {") || !strings.Contains(fx.Code[1], "window.fx = ") {
		t.Errorf("the effects: %d %d", code, len(fx.Code))
	}
	sk, _ := a.skills.Get("fx")
	if err := os.RemoveAll(filepath.Join(sk.Dir, "assets")); err != nil {
		t.Fatal(err)
	}
	if code, _, b := call(t, srv, "GET", "/api/effects", nil, true); code != 404 || !strings.Contains(string(b), "Library, Skills") {
		t.Errorf("without them: %d %s", code, b)
	}
}

// How large a model is, whatever the page does with it (testdata/page_sizes_test.js, with Node).
func TestAModelsSizeCountsWhateverThePageDoes(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("no Node to run the page's code with")
	}
	out, err := exec.Command(node, "testdata/page_sizes_test.js").CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	t.Log(strings.TrimSpace(string(out)))
}

// A person's way through both tabs, in a real (hidden) browser: things made larger and smaller, a look, a reload, and all as
// it was. three.js is stood in for (testdata/page-tabs), so nothing comes from the internet.
func TestAPersonTweaksAScene(t *testing.T) {
	if chromePath() == "" {
		t.Skip("no Chrome here")
	}
	a, srv, sess, folder := chatServer(t)
	a.skills.installBuiltins()
	for from, to := range map[string]string{"three.js": "lib/three.js", "addons/loaders/GLTFLoader.js": "lib/addons/loaders/GLTFLoader.js"} {
		b, err := os.ReadFile(filepath.Join("testdata", "page-tabs", from))
		if err != nil {
			t.Fatal(err)
		}
		os.MkdirAll(filepath.Dir(filepath.Join(folder, to)), 0o755)
		os.WriteFile(filepath.Join(folder, to), b, 0o644)
	}
	os.WriteFile(filepath.Join(folder, "assets", "chapel.glb"), []byte("4 10 6"), 0o644)
	os.WriteFile(filepath.Join(folder, "wait.js"), nil, 0o644)
	os.WriteFile(filepath.Join(folder, "assets", "grave stone.glb"), []byte("1 1 1 .5"), 0o644)
	// The chapel is measured first, to make it 8 high; there are five stones. It tells how high they are, and draws them.
	const page = `<!doctype html>
<html><head><title>A churchyard</title><style>body { margin: 0; background: #204060 }</style>
<script type="importmap">{ "imports": { "three": "./lib/three.js", "three/addons/": "./lib/addons/" } }</script></head>
<body><canvas id="c" width="900" height="500"></canvas>
<script src="wait.js"></script>
<script type="module">
import * as THREE from "three";
import { GLTFLoader } from "three/addons/loaders/GLTFLoader.js";
const scene = new THREE.Scene(), loader = new GLTFLoader(), x = document.getElementById("c").getContext("2d"), things = {};
const high = (o) => { const b = new THREE.Box3().setFromObject(o); return +(b.max.y - b.min.y).toFixed(3); };
loader.load("assets/chapel.glb", (g) => { const h = high(g.scene); g.scene.scale.setScalar(8 / h); scene.add(g.scene); things.chapel = g.scene; });
loader.load("assets/grave%20stone.glb?slow", (g) => { for (let i = 0; i < 5; i++) { const c = g.scene.clone(); c.position.set(i * 3, 0, 4); scene.add(c); things["stone" + i] = c; } });
const asked = []; addEventListener("message", (e) => { if (e.data && e.data.pictures) asked.push(...e.data.pictures); });
(function draw() {
  scene.updateMatrixWorld(); const now = {}; x.fillStyle = "#204060"; x.fillRect(0, 0, 900, 500); x.fillStyle = "#e0c090";
  Object.entries(things).forEach(([k, o], i) => { now[k] = high(o); x.fillRect(40 + i * 120, 480 - now[k] * 20, 80, now[k] * 20); }); parent.postMessage({ high: now, fx: [...document.querySelectorAll("*")].map((e) => e.localName).filter((n) => n.startsWith("fx-")).join(), asked: asked.sort().join() }, "*"); requestAnimationFrame(draw);
})();
</script>
</body></html>`
	reply := "Here it is.\n\n```html\n" + page + "\n```\n\nHave a look."
	if _, err := a.sessions.Edit(sess.ID, func(s *Session) {
		s.Folder = folder
		s.Messages = []SessionMessage{{Role: "user", Content: "a churchyard"}, {Role: "assistant", Content: reply}}
	}); err != nil {
		t.Fatal(err)
	}
	kept := func() string { s, _ := a.sessions.Get(sess.ID); return s.Messages[1].Content }

	p := openPage(t, srv.URL)
	p.eval(`document.querySelector("#setup").hidden = true; window.high = {}; window.parts = window.asked = ""; addEventListener("message", (e) => { if (e.data && e.data.high) { high = e.data.high; parts = e.data.fx; asked = e.data.asked; } }); 1`)
	p.press(`.modes [data-view="chat"]`)
	p.eval(`openSession("` + sess.ID + `").then(() => 1)`)
	p.untilTrue(`document.querySelector(".pt-tab.c3d:not([hidden])") && high.stone4 === 1 && high.chapel === 8`, "showing the scene and its tabs")
	const frame, state = `document.querySelector(".preview iframe")`, `pageTools.get(document.querySelector(".preview"))`
	reload := func() { // until the new page has said its first word: the old one still talks for a moment
		t.Helper()
		p.eval(`window.was = ` + state + `.page; 1`)
		p.press(`.preview-bar [data-code-act="reload"]`)
		p.untilTrue(state+`.page !== was`, "loaded again")
	}
	p.eval(`window.first = ` + frame + `; window.address = first.src; 1`)

	// The things of the scene, the biggest first, each with a way into Chimera3D (stood in for: it says what it's asked to open).
	p.eval(`S.edit3d = { ok: true }; openEdit3D = (what) => { window.opened = JSON.stringify(what); }; 1`)
	p.press(".pt-tab.c3d")
	p.untilTrue(`document.querySelectorAll(".pt-thing").length === 2`, "listing both")
	if got := p.eval(`[...document.querySelectorAll(".pt-thing")].map((e) => e.innerText.replace(/\s+/g, " ").trim()).join(" | ")`); got != "Chapel Edit 100% | Grave stone × 5 Edit 100%" {
		t.Errorf("the things: %q", got)
	}
	p.press(`[data-thing="grave stone"] [data-pt="edit"]`)
	if got := p.eval(`window.opened`); got != `{"chat":"`+sess.ID+`","path":"assets/grave stone.glb"}` {
		t.Errorf("Edit opens %s", got)
	}
	slide := func(sel, v string, done bool) {
		t.Helper()
		p.eval(`(()=>{const i=document.querySelector(` + jsText(sel) + `);i.value=` + jsText(v) + `;i.dispatchEvent(new Event("input",{bubbles:true}));if(` + map[bool]string{true: "1", false: "0"}[done] + `)i.dispatchEvent(new Event("change",{bubbles:true}));return 1})()`)
	}
	// Close to the middle is the middle: 100% is easy to find again.
	slide(`[data-size="chapel"]`, "3", true)
	if got := p.eval(`document.querySelector('[data-thing="chapel"]').innerText.replace(/\s+/g, " ").trim() + " " + document.querySelector('[data-size="chapel"]').value`); got != "Chapel Edit 100% 0" {
		t.Errorf("just beside the middle: %q", got)
	}
	// While it's moved the scene follows, and nothing is kept yet.
	slide(`[data-size="chapel"]`, "50", false)
	p.untilTrue(`high.chapel === 16 && high.stone4 === 1`, "making the chapel twice as large")
	if kept() != reply {
		t.Error("it's kept while it's being moved")
	}
	slide(`[data-size="chapel"]`, "-100", true)
	slide(`[data-size="grave stone"]`, "100", true)
	p.until(".pt-note", regexp.MustCompile(`^Kept in the page\.$`))
	p.untilTrue(`high.chapel === 2 && high.stone0 === 4 && high.stone4 === 4`, "as large as they were set")
	if got := kept(); !strings.Contains(got, `sizes(THREE, GLTFLoader, { "chapel": 0.25, "grave stone": 4 });`) || !strings.HasSuffix(got, "Have a look.") {
		t.Errorf("the reply:\n%s", got)
	}
	if p.eval(`String(window.first === `+frame+` && !!document.querySelector(".code-edited"))`) != "true" {
		t.Error("the picture was loaded anew, or the reply isn't marked as edited")
	}
	if got := p.eval(`fetch(document.querySelector(".preview-bar a.btn").href).then((r) => r.text()).then((t) => String(t.includes('"chapel": 0.25') && !t.includes("__chimeraTools")))`); got != "true" {
		t.Error("opened in a window of its own, the page isn't as it was changed")
	}
	// Its picture pressed, a thing swells for a moment, and is as large as before after it.
	p.eval(`window.most = window.same = 0; window.watch = setInterval(() => { most = Math.max(most, high.stone1 || 0); same = high.stone1 === 4 ? same + 1 : 0; }, 10); 1`)
	p.press(`[data-thing="grave stone"] .pt-pic`)
	p.untilTrue(`most > 4.3 && same > 60`, "showing which one it is")
	p.eval(`clearInterval(watch); 1`)
	// Asked while it swells, the page tells the size that was set, not the one of that moment; and nothing where none was set.
	swells := func(thing, sizes string) {
		t.Helper()
		p.eval(`window.heard = []; window.hear = (e) => { if (e.data && e.data.type === "chimera-tools" && e.data.things) heard.push(JSON.stringify(Object.fromEntries(Object.entries(e.data.sizes).sort()))); }; addEventListener("message", hear); toolSay(document.querySelector(".preview"), { point: ` + jsText(thing) + ` }); 1`)
		p.untilTrue(`(toolSay(document.querySelector(".preview"), { ask: true }), heard.length > 12)`, "answering")
		if got := p.eval(`removeEventListener("message", hear); [...new Set(heard)].join()`); got != sizes {
			t.Errorf("while the %s swells its size is told as %s", thing, got)
		}
	}
	swells("grave stone", `{"chapel":0.25,"grave stone":4}`)
	swells("chapel", `{"chapel":0.25,"grave stone":4}`)
	if got := p.eval(`[thingPath("game/index.html", "../assets/a%20b.glb?x=1"), thingPath("", "./assets/a.glb"), thingPath("game/index.html", "a.glb"), thingPath("", "https://a.example/a.glb"), thingPath("", "/a.glb")].join("|")`); got != "assets/a b.glb|assets/a.glb|game/a.glb||" {
		t.Errorf("where a model's file lies: %q", got)
	}
	// Loaded again, from the page itself.
	reload()
	p.untilTrue(`high.chapel === 2 && high.stone4 === 4 && asked === "chapel,grave stone"`, "as large after a reload, and asked once for a picture of each")
	if p.eval(`String(`+frame+`.src === address && document.querySelector(".preview-bar a.btn").href === address.replace("?in=chat", ""))`) != "true" {
		t.Error("the changed page has another address: each change would push an older preview out")
	}
	p.untilTrue(`document.querySelector('[data-thing="chapel"] [data-pt="one"]')?.textContent === "25%" && document.querySelector(".pt-thing").dataset.thing === "chapel"`, "saying so, the biggest as it was made still first")

	// A look: there at once, kept, its files beside the page, and there after a reload.
	p.press(".pt-tab")
	p.until(".pt-looks", regexp.MustCompile(`(?s)As it is.*Film.*ASCII.*Stars`))
	p.press(`.pt-look[data-look="Noir"]`)
	p.untilTrue(`/fx\(\{ look: "Noir", panel: false \}\)/.test(document.querySelector(".code pre code").textContent)`, "keeping the look")
	slide(`.pt-nums [data-fx="grain"]`, "0.8", true)
	p.untilTrue(`/fx\(\{ look: "Noir", grain: 0.8, panel: false \}\)/.test(document.querySelector(".code pre code").textContent)`, "keeping a number of it")
	for _, f := range []string{"looks.js", "fx.js", "c3d-sizes.js"} {
		if !fileExists(filepath.Join(folder, f)) {
			t.Errorf("%s isn't beside the page", f)
		}
	}
	p.untilTrue(`parts === "fx-picture"`, "in that look, with no panel of its own over it")
	// Downloaded, the page has the effects in it: beside it there would be none.
	if got := p.eval(`withEffects(document.querySelector(".code pre code").textContent).then((h) => [!/src="(looks|fx)\.js"/.test(h), h.includes("window.fxLooks = {"), h.includes("window.fx = "), h.includes('fx({ look: "Noir"')].join())`); got != "true,true,true,true" {
		t.Errorf("the downloaded page: %s", got)
	}
	slide(`.pt-nums [data-fx="vignette"]`, "0.3", true) // and Reload at once, before it's kept by itself; the panel is closed meanwhile
	p.press(".pt-tab")
	reload()
	p.untilTrue(`document.querySelector(".pt-tab").classList.contains("set") && !document.querySelector(".pt-panel")`, "saying by itself that it has a look")
	p.press(".pt-tab")
	p.untilTrue(`((s) => s.fx && s.look === "Noir" && s.set.grain === .8 && s.set.vignette === .3)(`+state+`)`, "in that look after a reload")

	// What's pressed while it's being loaded again counts, not what the page had.
	for _, look := range []string{"VHS", "none", "Film"} {
		if look == "Film" { // by then it's kept, and the page that comes is the one from before
			os.WriteFile(filepath.Join(folder, "wait.js"), []byte("for (const t = Date.now(); Date.now() - t < 1100;);"), 0o644)
		}
		p.eval(`window.was = ` + state + `.page; document.querySelector('.preview-bar [data-code-act="reload"]').click(); document.querySelector('.pt-look[data-look="` + look + `"]').click(); 1`)
		kept, on := `/look: "`+look+`", panel/`, look
		if look == "none" {
			kept, on = `/^(?![^]*page-look)/`, ""
		}
		p.untilTrue(state+`.page !== was && `+state+`.fx && `+state+`.look === "`+on+`" && (`+state+`.fx.look || "") === "`+on+`" && `+kept+`.test(document.querySelector(".code pre code").textContent)`, "in the look that was pressed last, "+look)
	}

	os.WriteFile(filepath.Join(folder, "wait.js"), nil, 0o644)

	// All as it was: the very words the model wrote, with no mark on them.
	p.press(`.pt-look[data-look="none"]`)
	p.untilTrue(`!/page-look/.test(document.querySelector(".code pre code").textContent)`, "without the look")
	reload()
	p.untilTrue(state+`.fx`, "loaded without it")
	p.press(`.pt-look[data-look="Stars"]`)
	p.untilTrue(`parts === "fx-picture"`, "in another look")
	p.press(`.pt-look[data-look="none"]`)
	p.untilTrue(`parts === "" && !/page-look/.test(document.querySelector(".code pre code").textContent)`, "with nothing left of the effects")
	p.press(".pt-tab.c3d")
	p.press(`[data-pt="made"]`)
	p.untilTrue(`high.chapel === 8 && high.stone4 === 1 && !document.querySelector(".code-edited")`, "as it was")
	swells("chapel", `{}`)
	for _, c := range []struct{ size, told string }{{"2", `{"chapel":2}`}, {"1", `{}`}} { // set while it swells, the new size counts at once
		p.eval(`window.heard = []; addEventListener("message", hear); ((h) => { toolSay(h, { point: "chapel" }); toolSay(h, { sizes: { chapel: ` + c.size + ` } }); toolSay(h, { ask: true }); })(document.querySelector(".preview")); 1`)
		p.untilTrue(`heard.length > 0`, "answering")
		if got := p.eval(`removeEventListener("message", hear); heard.pop()`); got != c.told {
			t.Errorf("set to %s while it swells, its size is told as %s", c.size, got)
		}
	}
	if got := kept(); got != reply {
		t.Errorf("the reply isn't as it was:\n%s", got)
	}
	if s, _ := a.sessions.Get(sess.ID); s.Messages[1].AsWritten != "" {
		t.Error("it still counts as changed")
	}
	// A game in 2D that a model wrote into the chat's folder: nothing for Chimera3D there, and a look is kept in the file.
	const game = "<!doctype html><html><body style='margin:0'><canvas id=c width=900 height=500></canvas><script>const x = c.getContext('2d'); x.fillStyle = '#c33'; x.fillRect(0, 0, 900, 500);</script></body></html>"
	os.MkdirAll(filepath.Join(folder, "game"), 0o755)
	os.WriteFile(filepath.Join(folder, "game", "index.html"), []byte(game), 0o644)
	other := saveChat(t, a.sessions, "a game", "make a game")
	if _, err := a.sessions.Edit(other.ID, func(s *Session) {
		s.Folder = folder
		s.Messages = []SessionMessage{{Role: "user", Content: "a game"}, {Role: "assistant", Content: "It's in your folder.", Rounds: []ToolRound{{Calls: []ToolCall{{Name: "write_file", File: "game/index.html", Result: "Wrote it."}}}}}}
	}); err != nil {
		t.Fatal(err)
	}
	p.eval(`openSession("` + other.ID + `").then(() => 1)`)
	p.untilTrue(`document.querySelector(".pagefile .pt-tab:not([hidden])")`, "showing the game and its tab")
	if got := p.eval(`[...document.querySelectorAll(".pt-tab:not([hidden])")].map((b) => b.innerText.trim()).join()`); got != "Effects" {
		t.Errorf("the game's tabs: %q", got)
	}
	p.press(".pagefile .pt-tab")
	p.press(`.pt-look[data-look="Game Boy"]`)
	p.until(".pt-note", regexp.MustCompile(`^Kept in the page\.$`))
	if b, _ := os.ReadFile(filepath.Join(folder, "game", "index.html")); !strings.Contains(string(b), `fx({ look: "Game Boy", panel: false })`) || !fileExists(filepath.Join(folder, "game", "fx.js")) {
		t.Errorf("the game's file:\n%s", b)
	}
	p.press(`.pt-look[data-look="none"]`)
	for end := time.Now().Add(20 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		b, _ := os.ReadFile(filepath.Join(folder, "game", "index.html"))
		if string(b) == game {
			break
		}
		if time.Now().After(end) {
			t.Fatalf("the game's file isn't as it was:\n%s", b)
		}
	}
	p.eval(`openSession("` + sess.ID + `").then(() => 1)`)
	p.untilTrue(`document.querySelector(".code .pt-tab.c3d:not([hidden])")`, "back at the scene")

	// Without a folder the preview brings the effects itself, and doesn't ask for one; a picture of the page's own is another matter.
	bare := saveChat(t, a.sessions, "a game with a look", "make a game")
	for _, c := range []struct{ more, says string }{{"<script src=\"looks.js\"></script><script src=\"fx.js\"></script><script>fx({ look: 'Film' })</script>", ""}, {"<img src=\"cat.png\">", "This chat has no folder"}} {
		if _, err := a.sessions.Edit(bare.ID, func(s *Session) {
			s.Folder = ""
			s.Messages = []SessionMessage{{Role: "user", Content: "a game"}, {Role: "assistant", Content: "Here.\n\n```html\n" + strings.Replace(game, "</body>", c.more+"</body>", 1) + "\n```\n"}}
		}); err != nil {
			t.Fatal(err)
		}
		p.eval(`openSession("` + sess.ID + `").then(() => openSession("` + bare.ID + `")).then(() => 1)`)
		p.untilTrue(`document.querySelector(".code .preview iframe") && /fillRect/.test(document.querySelector(".code pre code").textContent)`, "showing the game")
		if got := p.eval(`(document.querySelector(".preview-bar .fine") || {}).textContent || ""`); (c.says == "") != (got == "") || !strings.HasPrefix(got, c.says) {
			t.Errorf("%s: it says %q", c.more, got)
		}
	}
	p.eval(`openSession("` + sess.ID + `").then(() => 1)`)
	p.untilTrue(`document.querySelector(".code .pt-tab.c3d:not([hidden])")`, "back at the scene once more")

	// A link followed in it leads to a page without the tabs.
	os.WriteFile(filepath.Join(folder, "two.html"), []byte("<!doctype html><title>Two</title><canvas width=900 height=500></canvas>"), 0o644)
	p.eval(frame + `.src = ` + frame + `.src.replace(/\?.*/, "two.html"); 1`)
	p.untilTrue(`[...document.querySelectorAll(".pt-tab")].every((b) => b.hidden) && !document.querySelector(".pt-panel")`, "without tabs where there's nothing to do")
}

// The looks a person sees in the tab are those the skill names, and each of its numbers has a place there.
func TestTheEffectsTabShowsAllThereIs(t *testing.T) {
	fx, _ := os.ReadFile("skills/fx/assets/fx.js")
	looks, _ := os.ReadFile("skills/fx/assets/looks.js")
	tab, _ := os.ReadFile("web/page-tabs.js")
	said, _ := os.ReadFile("skills/fx/SKILL.md")
	groups := regexp.MustCompile(`(?s)const FX_GROUPS = (\[.*?\]);\n`).FindSubmatch(tab)
	numbers := regexp.MustCompile(`(?s)const NUMBERS = \{(.*?)\n\};`).FindSubmatch(fx)
	if groups == nil || numbers == nil {
		t.Fatal("fx.js or page-tabs.js has moved")
	}
	for _, m := range regexp.MustCompile(`(\w+): \['`).FindAllSubmatch(numbers[1], -1) {
		if n := string(m[1]); !slices.Contains([]string{"strength", "lutStrength"}, n) && !regexp.MustCompile(`\b`+n+`\b`).Match(groups[1]) {
			t.Errorf("%s has no slider in the tab", n)
		}
	}
	list := regexp.MustCompile("(?s)## Looks\n(.*?)\n\n").FindSubmatch(said)
	for _, m := range regexp.MustCompile(`(?m)^  "([^"]+)": \{`).FindAllSubmatch(looks, -1) {
		if list == nil || !strings.Contains(string(list[1]), "`"+string(m[1])+"`") {
			t.Errorf("SKILL.md doesn't name the look %s", m[1])
		}
	}
}
