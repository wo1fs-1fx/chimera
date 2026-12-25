package main

// A file of three.js that a page asks for where it isn't (Dec 25 2026). Models know that three.js has an OrbitControls.js
// and often not where: it's under examples/jsm/, which an import map has to name. A page of that night asked jsDelivr for
// it one folder too high, was told "404" five times, and its model tried five other things. So Chimera works out where
// such a file is, asks the library's server whether it's there, and says so.

import (
	"context"
	"net/http"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"
)

var (
	threeFileRe = regexp.MustCompile(`^(https://(?:cdn\.jsdelivr\.net/npm|unpkg\.com)/three(?:@[\w.-]+)?/)([\w./-]+\.js): 404\b`)
	threeCoreRe = regexp.MustCompile(`^three(?:\.\w+)*\.js$`)
	// threeAddons are the folders of its add-ons, and what the names in the most used ones end with.
	threeAddons = []string{"controls", "loaders", "postprocessing", "shaders", "utils", "geometries", "objects", "environments", "math", "renderers", "lights", "lines", "effects", "curves", "exporters", "helpers", "interactive", "misc", "modifiers", "animation", "csm", "libs", "physics", "textures", "tsl", "webxr"}
	threeEnds   = [][2]string{{"Controls.js", "controls"}, {"Loader.js", "loaders"}, {"Pass.js", "postprocessing"}, {"Composer.js", "postprocessing"}, {"Shader.js", "shaders"}, {"Utils.js", "utils"}, {"Geometry.js", "geometries"}, {"Environment.js", "environments"}, {"Exporter.js", "exporters"}}
)

// libraryHas asks a library's server whether it has a file; tests put their own in its place.
var libraryHas = func(ctx context.Context, url string) bool {
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, url, nil)
	if err != nil {
		return false
	}
	req.Header.Set("User-Agent", webUA)
	res, err := webHTTP.Do(req)
	if err != nil {
		return false
	}
	res.Body.Close()
	return res.StatusCode == http.StatusOK
}

// threePlace is where in three.js's package a file asked for at rest should be; "" when that isn't clear, or it was there.
func threePlace(rest string) string {
	name := path.Base(rest)
	if threeCoreRe.MatchString(name) {
		if rest == "build/"+name {
			return ""
		}
		return "build/" + name
	}
	folder := strings.ToLower(path.Base(path.Dir(rest)))
	if !slices.Contains(threeAddons, folder) {
		folder = ""
		for _, e := range threeEnds {
			if strings.HasSuffix(name, e[0]) {
				folder = e[1]
				break
			}
		}
	}
	if folder == "" || rest == "examples/jsm/"+folder+"/"+name {
		return ""
	}
	return "examples/jsm/" + folder + "/" + name
}

// whereLibrariesAre adds to each file of three.js that didn't load where it is, once its server has said it's there.
func whereLibrariesAre(ctx context.Context, failed []string) []string {
	asked := 0
	for i, s := range failed {
		m := threeFileRe.FindStringSubmatch(s)
		if m == nil || asked == 3 {
			continue
		}
		at := threePlace(m[2])
		if at == "" {
			continue
		}
		asked++
		if !libraryHas(ctx, m[1]+at) {
			continue
		}
		failed[i] = s + ". It's at " + m[1] + at
		if strings.HasPrefix(at, "examples/jsm/") {
			failed[i] += `: in the import map, "three/addons/" is "` + m[1] + `examples/jsm/"`
		} else {
			failed[i] += `: in the import map, "three" is "` + m[1] + at + `"`
		}
	}
	return failed
}
