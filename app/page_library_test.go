package main

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestAMissingPartOfThreeJSIsPointedTo(t *testing.T) {
	was := libraryHas
	defer func() { libraryHas = was }()
	var asked []string
	libraryHas = func(_ context.Context, u string) bool {
		asked = append(asked, u)
		return !strings.Contains(u, "MadeUp")
	}
	const cdn, un = "https://cdn.jsdelivr.net/npm/three@0.170.0/", "https://unpkg.com/three@0.170.0/"
	addons := func(base, at string) string {
		return ". It's at " + base + "examples/jsm/" + at + `: in the import map, "three/addons/" is "` + base + `examples/jsm/"`
	}
	core := `. It's at ` + cdn + `build/three.module.js: in the import map, "three" is "` + cdn + `build/three.module.js"`
	for in, more := range map[string]string{
		cdn + "controls/OrbitControls.js: 404":                                          addons(cdn, "controls/OrbitControls.js"),
		cdn + "addons/controls/OrbitControls.js: 404 Not Found":                         addons(cdn, "controls/OrbitControls.js"),
		cdn + "examples/js/postprocessing/UnrealBloomPass.js: 404":                      addons(cdn, "postprocessing/UnrealBloomPass.js"),
		cdn + "examples/jsm/Utils/BufferGeometryUtils.js: 404":                          addons(cdn, "utils/BufferGeometryUtils.js"),
		cdn + "examples/jsm/Objects/Water.js: 404":                                      addons(cdn, "objects/Water.js"),
		cdn + "OrbitControls.js: 404":                                                   addons(cdn, "controls/OrbitControls.js"),
		un + "src/loaders/GLTFLoader.js: 404":                                           addons(un, "loaders/GLTFLoader.js"),
		cdn + "three.module.js: 404":                                                    core,
		cdn + "examples/jsm/controls/OrbitControls.js: 404":                             "", // it was the right place
		cdn + "build/three.module.js: 404":                                              "",
		cdn + "controls/MadeUpControls.js: 404":                                         "", // no such file
		cdn + "things/stuff.js: 404":                                                    "",
		cdn + "controls/OrbitControls.js: net::ERR_INTERNET_DISCONNECTED":               "",
		"https://example.com/three@0.170.0/controls/OrbitControls.js: 404":              "",
		"https://cdn.jsdelivr.net/npm/three@0.170.0/controls/OrbitControls.js?x=1: 404": "",
		"`three.js`: not in the chat's folder (404)":                                    "",
	} {
		if got := whereLibrariesAre(t.Context(), []string{in}); got[0] != in+more {
			t.Errorf("%s:\n%s", in, strings.TrimPrefix(got[0], in))
		}
	}
	asked = nil
	many := []string{cdn + "controls/A.js: 404", cdn + "controls/B.js: 404", "x", cdn + "controls/C.js: 404", cdn + "controls/D.js: 404"}
	if got := whereLibrariesAre(t.Context(), many); len(asked) != 3 || got[4] != cdn+"controls/D.js: 404" {
		t.Errorf("asked %d times: %q", len(asked), asked)
	}
}

// The play of a page and check_page both say it (this one asks jsDelivr itself).
func TestAPageHearsWhereItsLibraryIs(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 6*time.Second)
	defer cancel()
	const cdn = "https://cdn.jsdelivr.net/npm/three@0.170.0/"
	if chromePath() == "" || !libraryHas(ctx, cdn+"examples/jsm/controls/OrbitControls.js") {
		t.Skip("no Chrome here, or no internet")
	}
	if libraryHas(ctx, cdn+"controls/OrbitControls.js") {
		t.Fatal("a file that isn't there counts as there")
	}
	dir := t.TempDir()
	page := `<!doctype html><html><head><title>Orbit</title></head><body><p>A small scene that wants to be turned around by hand.</p><script type="module" src="` + cdn + `controls/OrbitControls.js"></script></body></html>`
	want := cdn + "controls/OrbitControls.js: 404. It's at " + cdn + `examples/jsm/controls/OrbitControls.js: in the import map, "three/addons/" is "` + cdn + `examples/jsm/"`
	if pc := playPage(t.Context(), page, dir, false); len(pc.Problems) != 1 || pc.Problems[0] != "didn't load: "+want {
		t.Errorf("played: %+v", pc)
	}
	writeDeskFile(t, dir+"/orbit.html", page)
	ts := &toolSet{app: &App{dataDir: t.TempDir()}, engine: "x", folder: dir, set: toolSetSite}
	if res, shown, _ := toolCall(t, ts, "check_page", `{"path":"orbit.html","wait_seconds":1}`); !strings.Contains(res, "Didn't load (1):\n- "+want+"\n") {
		t.Errorf("(%s) %s", shown, res)
	}
}
