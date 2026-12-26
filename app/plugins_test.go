package main

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func testHubWithPlugins(t *testing.T, plugins ...PluginInfo) (*Hub, *hubDevice) {
	t.Helper()
	h := NewHub(filepath.Join(t.TempDir(), "hub.json"), 0)
	h.lib = loadLibrary(filepath.Join(t.TempDir(), "library.json"))
	var tools []ToolInfo
	for _, p := range plugins {
		tools = append(tools, ToolInfo{ID: "plugin:" + p.ID, Have: p.Have})
	}
	worker := &hubDevice{ID: "w", Name: "Studio Mac", Owner: "Alex", online: true, lending: true, ollamaOK: true,
		lastSeen: time.Now(), slots: 1, lendPlugins: true, profile: DeviceProfile{Tools: tools, Plugins: plugins}}
	asker := &hubDevice{ID: "a", Name: "Laptop", Owner: "Sam", online: true, lastSeen: time.Now()}
	h.st.Devices["w"], h.st.Devices["a"] = worker, asker
	h.syncPluginEntriesLocked(worker)
	return h, asker
}

var shadowPlugin = PluginInfo{ID: "perspective-shadow", Name: "Perspective studio shadow", Version: "0.1.0",
	Summary: "Gives a picture of a machine a realistic studio shadow on a clean background.", Have: true,
	Tags: []string{"shadow", "product photo"}, Accepts: []string{"image/png", "image/jpeg"}}

var otherShadow = PluginInfo{ID: "quick-shadow", Name: "Quick drop shadow", Version: "1.0.0",
	Summary: "A simple drop shadow under any cut-out.", Have: true, Tags: []string{"shadow"}, Accepts: []string{"image/*"}}

var upscaler = PluginInfo{ID: "upscale", Name: "Upscaler", Version: "1.0.0", Summary: "Makes small pictures bigger and sharper.",
	Have: true, Tags: []string{"upscale", "resolution"}, Accepts: []string{"image/png"}}

func TestPluginSearchRelevanceThenRating(t *testing.T) {
	h, asker := testHubWithPlugins(t, shadowPlugin, otherShadow, upscaler)
	// Both shadow plugins are relevant; with no ratings the prior ties them and relevance decides.
	got := h.pluginCandidatesLocked(asker, "add a soft studio shadow under this machine", "image/png", false, pluginScope{})
	if len(got) != 2 {
		t.Fatalf("want the 2 shadow plugins, got %+v", got)
	}
	if got[0].ID != "perspective-shadow" {
		t.Fatalf("unrated: the more relevant plugin should lead, got %s", got[0].ID)
	}
	// Ratings decide between plugins that match about as well: quick-shadow gets 5s, perspective 2s and 3s.
	for _, r := range []int{5, 5, 5} {
		h.ratePluginLocked("quick-shadow", r)
	}
	for _, r := range []int{2, 3} {
		h.ratePluginLocked("perspective-shadow", r)
	}
	got = h.pluginCandidatesLocked(asker, "add a shadow", "image/png", false, pluginScope{})
	if len(got) != 2 || got[0].ID != "quick-shadow" || got[0].Rating != 5 || got[0].Rated != 3 {
		t.Fatalf("the better rated of two plugins that match equally should lead: %+v", got)
	}
	// Not over one that matches much better: a soft studio shadow under a machine is
	// perspective-shadow's job (1.25 before the cap, quick-shadow 0.75).
	got = h.pluginCandidatesLocked(asker, "add a soft studio shadow under this machine", "image/png", false, pluginScope{})
	if got[0].ID != "perspective-shadow" || got[1].ID != "quick-shadow" {
		t.Fatalf("the much more relevant plugin should still lead: %+v", got)
	}
	// Relevance is compared before the cap: both match "a drop shadow for this studio product photo"
	// fully (1.00 shown), but perspective-shadow matches more of it (1.42 against 1.00).
	got = h.pluginCandidatesLocked(asker, "a drop shadow for this studio product photo", "image/png", false, pluginScope{})
	if len(got) != 2 || got[0].ID != "perspective-shadow" || got[0].Relevance != 1 || got[1].Relevance != 1 {
		t.Fatalf("the plugin that matches more of the request should lead: %+v", got)
	}
	// An irrelevant request finds neither shadow plugin.
	if got := h.pluginCandidatesLocked(asker, "make this picture bigger and sharper", "image/png", false, pluginScope{}); len(got) != 1 || got[0].ID != "upscale" {
		t.Fatalf("want only the upscaler, got %+v", got)
	}
	// A JPEG can't go to a PNG-only plugin.
	for _, c := range h.pluginCandidatesLocked(asker, "upscale", "image/jpeg", false, pluginScope{}) {
		if c.ID == "upscale" {
			t.Fatal("upscale only takes PNG")
		}
	}
}

// The pool's best rated Head is on someone else's computer, and the asker has its
// own: with "Run on" set to the asker's computer, or "Only my devices", the search
// must offer the asker's Head, not one the step could never be sent to.
func TestPluginSearchKeepsToRunOnAndOnlyMine(t *testing.T) {
	theirs := PluginInfo{ID: "hunyuan3d-glb-mac", Name: "Hunyuan3D picture to 3D mesh (GLB)", Version: "0.1.0",
		Summary: "Turns a picture into a 3D mesh.", Have: true, Tags: []string{"3d", "mesh"}, Accepts: []string{"image/png"}}
	ours := PluginInfo{ID: "hunyuan3d-mac", Name: "Hunyuan3D textured 3D model from a picture", Version: "0.1.0",
		Summary: "Turns a picture into a textured 3D model.", Have: true, Tags: []string{"3d", "mesh", "texture"}, Accepts: []string{"image/png"}}
	h, asker := testHubWithPlugins(t, theirs)
	asker.lending, asker.ollamaOK, asker.lendPlugins, asker.slots = true, true, true, 1
	asker.profile = DeviceProfile{Tools: []ToolInfo{{ID: "plugin:" + ours.ID, Have: true}}, Plugins: []PluginInfo{ours}}
	h.syncPluginEntriesLocked(asker)
	for _, r := range []int{5, 5, 5} {
		h.ratePluginLocked(theirs.ID, r)
	}
	const q = "can u turn this into a 3d mesh" // both match it about as well (1.25 and 1.17), so the stars decide
	if got := h.pluginCandidatesLocked(asker, q, "image/png", false, pluginScope{}); len(got) != 2 || got[0].ID != theirs.ID {
		t.Fatalf("anywhere: want both, the better rated first, got %+v", got)
	}
	for _, scope := range []pluginScope{{Target: asker.ID}, {Private: true}, {Target: asker.ID, Private: true}} {
		got := h.pluginCandidatesLocked(asker, q, "image/png", false, scope)
		if len(got) != 1 || got[0].ID != ours.ID || got[0].Devices != 1 {
			t.Fatalf("%+v: want only the asker's own Head, got %+v", scope, got)
		}
	}
	if got := h.pluginCandidatesLocked(asker, q, "image/png", false, pluginScope{Target: "w"}); len(got) != 1 || got[0].ID != theirs.ID {
		t.Fatalf("Run on the other computer: want its Head only, got %+v", got)
	}
	// The hub's endpoint reads the scope from the query.
	rec := httptest.NewRecorder()
	h.handlePlugins(rec, httptest.NewRequest("GET", "/v1/plugins?q=3d+model&accepts=image/png&target=a", nil), asker)
	var out struct{ Plugins []PluginCandidate }
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || len(out.Plugins) != 1 || out.Plugins[0].ID != ours.ID {
		t.Fatalf("GET /v1/plugins with target: %s", rec.Body.String())
	}
}

func TestPluginNotLentToOthers(t *testing.T) {
	h, asker := testHubWithPlugins(t, shadowPlugin)
	h.st.Devices["w"].lendPlugins = false
	if got := h.pluginCandidatesLocked(asker, "shadow", "image/png", false, pluginScope{}); len(got) != 0 {
		t.Fatalf("a device that doesn't lend plugins must not be offered: %+v", got)
	}
	st := &hubStep{Kind: "run_plugin", Plugin: "perspective-shadow", RequesterOwner: "Sam", Exclude: map[string]bool{}}
	if _, _, ok := h.fits(h.st.Devices["w"], st); ok {
		t.Fatal("fits must refuse another owner's step when plugins aren't lent")
	}
	st.RequesterOwner = "Alex" // the owner's own request still runs
	if _, _, ok := h.fits(h.st.Devices["w"], st); !ok {
		t.Fatal("the owner's own plugin step should fit")
	}
}

func TestPluginFlaggedAfterBadRatings(t *testing.T) {
	h, asker := testHubWithPlugins(t, shadowPlugin)
	for i := 0; i < 3; i++ {
		h.ratePluginLocked("perspective-shadow", 1)
	}
	if e := h.pluginEntryLocked("perspective-shadow"); e.Status != "flagged" {
		t.Fatalf("want flagged, got %s", e.Status)
	}
	if got := h.pluginCandidatesLocked(asker, "shadow", "image/png", false, pluginScope{}); len(got) != 0 {
		t.Fatal("a flagged plugin isn't picked")
	}
}

func TestPluginVerifiedByFirstRun(t *testing.T) {
	h, _ := testHubWithPlugins(t, shadowPlugin)
	st := &hubStep{Kind: "run_plugin", Plugin: "perspective-shadow", RequesterOwner: "Sam", Files: []StepFile{{Name: "a.png"}}}
	h.pluginStepDoneLocked(st, h.st.Devices["w"], "done")
	e := h.pluginEntryLocked("perspective-shadow")
	if e.Status != "verified" || e.Uses != 1 || len(e.Checks) != 1 || e.Checks[0].Kind != "run" {
		t.Fatalf("want verified after a run that returned files: %+v", e)
	}
	// A new version keeps its ratings but proves itself again.
	e.Stars, e.Rated = 9, 2
	newer := shadowPlugin
	newer.Version = "0.2.0"
	h.st.Devices["w"].profile.Plugins = []PluginInfo{newer}
	h.syncPluginEntriesLocked(h.st.Devices["w"])
	if e.Status != "unverified" || e.Version != "0.2.0" || e.Rated != 2 {
		t.Fatalf("new version: %+v", e)
	}
}

func TestCleanOptions(t *testing.T) {
	var schema optionSchema
	raw := `{"type":"object","properties":{
		"style":{"type":"string","enum":["soft","left","right"]},
		"darkness":{"type":"number","minimum":0.1,"maximum":1},
		"samples":{"type":"integer","minimum":16,"maximum":1024},
		"accurate_3d":{"type":"boolean"},
		"outputs":{"type":"array","items":{"type":"string","enum":["background","transparent","shadow_only"]}}}}`
	if err := json.Unmarshal([]byte(raw), &schema); err != nil {
		t.Fatal(err)
	}
	got := cleanOptions(schema, map[string]any{
		"style": "left", "darkness": 3.0, "samples": 99.6, "accurate_3d": "yes", "outputs": []any{"transparent", "bogus"},
		"rm_rf": true,
	})
	if got["style"] != "left" || got["darkness"] != 1.0 || got["samples"] != 100.0 {
		t.Fatalf("got %+v", got)
	}
	if _, ok := got["accurate_3d"]; ok {
		t.Fatal("a string isn't a boolean")
	}
	if _, ok := got["rm_rf"]; ok {
		t.Fatal("unknown options are dropped")
	}
	if o := got["outputs"].([]any); len(o) != 1 || o[0] != "transparent" {
		t.Fatalf("outputs: %+v", got["outputs"])
	}
	if got := cleanOptions(schema, map[string]any{"style": "upside-down"}); len(got) != 0 {
		t.Fatal("values outside the enum are dropped")
	}
}

func TestReadManifestRejectsBadPlugins(t *testing.T) {
	dir := t.TempDir()
	write := func(m string) {
		if err := os.WriteFile(filepath.Join(dir, "plugin.json"), []byte(m), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(`{"id":"Bad ID","entry":"run.py"}`)
	if _, _, err := readManifest(dir); err == nil {
		t.Fatal("bad id accepted")
	}
	write(`{"id":"ok-plugin","entry":"../../etc/run.py"}`)
	if _, _, err := readManifest(dir); err == nil {
		t.Fatal("entry outside the folder accepted")
	}
	write(`{"id":"ok-plugin","entry":"run.py","timeout_s":999999}`)
	m, _, err := readManifest(dir)
	if err != nil || m.TimeoutS != 7200 || m.Name != "ok-plugin" {
		t.Fatalf("got %+v %v", m, err)
	}
}

func TestCollectPluginFilesStaysInOutputFolder(t *testing.T) {
	root := t.TempDir()
	out := filepath.Join(root, "out")
	os.MkdirAll(out, 0o755)
	os.WriteFile(filepath.Join(root, "secret.txt"), []byte("no"), 0o644)
	os.WriteFile(filepath.Join(out, "a.png"), pngHeader(640, 480), 0o644)
	var po pluginOutput
	json.Unmarshal([]byte(`{"ok":true,"files":[{"path":"../secret.txt"}]}`), &po)
	if files, err := collectPluginFiles(out, po); err == nil && len(files) == 1 && files[0].Name == "secret.txt" {
		t.Fatal("read a file outside the output folder")
	}
	json.Unmarshal([]byte(`{"ok":true,"files":[{"path":"a.png"}]}`), &po)
	files, err := collectPluginFiles(out, po)
	if err != nil || len(files) != 1 || files[0].Width != 640 || files[0].Height != 480 || files[0].MIME != "image/png" {
		t.Fatalf("got %+v %v", files, err)
	}
	// No list: everything in the folder.
	files, err = collectPluginFiles(out, pluginOutput{OK: true})
	if err != nil || len(files) != 1 {
		t.Fatalf("got %+v %v", files, err)
	}
}

func TestMacPluginSandboxProfile(t *testing.T) {
	dir := t.TempDir()
	// as installed: the plugin, the step's run folder and the cache all live in Chimera's data folder
	data := filepath.Join(dir, "data")
	plug := filepath.Join(data, "plugins", "x")
	run, cache := filepath.Join(data, "plugin-runs", "x-1"), filepath.Join(data, "plugin-cache", "x")
	for _, d := range []string{plug, cache, run} {
		os.MkdirAll(d, 0o755)
	}
	// the probe names a folder that contains the data folder, plus a missing and a relative path
	p := macPluginSandboxProfile("/usr/bin/python3", []string{plug, dir, "/does/not/exist", "relative/path"}, []string{run, cache}, []string{data}, pluginNet{})
	lines := strings.Split(p, "\n")
	at := func(line string) int {
		for i, l := range lines {
			if l == line {
				return i
			}
		}
		t.Fatalf("profile lacks the line %s:\n%s", line, p)
		return -1
	}
	sub := func(ps ...string) string {
		var b strings.Builder
		for _, x := range ps {
			b.WriteString(` (subpath "` + x + `")`)
			if r := resolved(x); r != x { // macOS temp folders are under /var, a link to /private/var; the profile names both
				b.WriteString(` (subpath "` + r + `")`)
			}
		}
		return b.String()
	}
	homes := at(`(deny file-read* (subpath "/Users") (subpath "/Volumes") (subpath "/private/var/root"))`)
	reads := at(`(allow file-read*` + sub(plug, dir, "/usr", run, cache) + `)`)
	hidden := at(`(deny file-read*` + sub(data) + `)`)
	back := at(`(allow file-read*` + sub(plug, run, cache) + `)`)
	if !(homes < reads && reads < hidden && hidden < back) {
		t.Fatalf("the data folder must be hidden after the reads are allowed (a read folder contains it), then only the plugin, run and cache allowed back:\n%s", p)
	}
	if !strings.HasSuffix(p, `(deny file-write*`+sub(data)+`)`+"\n"+`(allow file-write*`+sub(run, cache)+`)`) {
		t.Fatalf("the data folder isn't writable except the run and cache folders:\n%s", p)
	}
	at("(deny network*)")
	at("(deny file-write*)")
	meta := lines[at(lines[hidden+2])]
	if !strings.HasPrefix(meta, "(allow file-read-metadata") || !strings.Contains(meta, `(literal "`+dir+`")`) ||
		strings.Contains(meta, `(literal "/")`) || strings.Contains(meta, "subpath") {
		t.Fatalf("the folders above the allowed ones are stat-able (literal only, not /):\n%s", meta)
	}
	if strings.Contains(p, "/does/not/exist") || strings.Contains(p, "relative/path") {
		t.Fatalf("missing or relative paths must be left out:\n%s", p)
	}
	writes := p[strings.Index(p, "(allow file-write*"):]
	if !strings.Contains(writes, run) || !strings.Contains(writes, cache) || strings.Contains(writes, plug) {
		t.Fatalf("writes only to the run and cache folders:\n%s", writes)
	}
	for _, l := range lines {
		if strings.HasPrefix(l, "(allow file-") && !strings.Contains(l, "(subpath ") && !strings.Contains(l, "(literal ") {
			t.Fatalf("an allow rule with no filter applies to every path: %s\n%s", l, p)
		}
	}
	// a shell's folder is /bin, not all that's above it
	if sh := macPluginSandboxProfile("/bin/sh", nil, []string{run}, nil, pluginNet{}); strings.Contains(sh, `(subpath "/")`) {
		t.Fatalf("a program in /bin may read everything:\n%s", sh)
	}
	// nothing to allow: no unfiltered allow rule appears
	none := macPluginSandboxProfile("/no/such/python", nil, nil, nil, pluginNet{})
	for _, l := range strings.Split(none, "\n") {
		if l == "(allow file-read*)" || l == "(allow file-read-metadata)" || l == "(allow file-write*)" {
			t.Fatalf("an empty list must leave the rule out, not allow everything:\n%s", none)
		}
	}
}

func pngHeader(w, h int) []byte {
	b := []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\x0dIHDR")
	b = binary.BigEndian.AppendUint32(b, uint32(w))
	b = binary.BigEndian.AppendUint32(b, uint32(h))
	return append(b, 8, 6, 0, 0, 0, 0, 0, 0, 0)
}

func TestImageSize(t *testing.T) {
	if w, h := imageSize(pngHeader(1080, 720)); w != 1080 || h != 720 {
		t.Fatalf("png %dx%d", w, h)
	}
	// VP8X: 24-bit sizes minus one at bytes 24..29
	webp := make([]byte, 40)
	copy(webp, "RIFF")
	copy(webp[8:], "WEBPVP8X")
	webp[24], webp[25], webp[26] = 0x37, 0x04, 0 // 1080-1 = 0x437
	webp[27], webp[28], webp[29] = 0xCF, 0x02, 0 // 720-1 = 0x2CF
	if w, h := imageSize(webp); w != 1080 || h != 720 {
		t.Fatalf("webp %dx%d", w, h)
	}
}

func TestFilesAreServedSafely(t *testing.T) {
	a := &App{sessions: NewSessionStore(t.TempDir())}
	svg := []byte(`<?xml version="1.0"?><svg xmlns="http://www.w3.org/2000/svg"><script>fetch("/api/quit",{method:"POST",headers:{"X-Chimera":"1"}})</script></svg>`)
	png := pngHeader(4, 4)
	fs, _ := a.sessions.SaveFile("abc123", "evil.svg", "image/png", svg)
	fp, _ := a.sessions.SaveFile("abc123", "ok.png", "image/png", png)
	mux := http.NewServeMux()
	a.fileRoutes(mux)
	get := func(id string) *httptest.ResponseRecorder {
		rr := httptest.NewRecorder()
		mux.ServeHTTP(rr, httptest.NewRequest("GET", "/api/files/abc123/"+id, nil))
		return rr
	}
	// An SVG that calls itself a PNG: a download when it's opened, and boxed in with no scripts should a browser show it all
	// the same (TestAToolsSVGNeverRunsItsScript has a real one try).
	if h := get(fs.ID).Header(); h.Get("Content-Type") == "image/png" || h.Get("Content-Disposition") != "attachment" ||
		h.Get("Content-Security-Policy") != "default-src 'none'; sandbox" || h.Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("an SVG must download, never open as a page: %v", h)
	}
	if rr := get(fp.ID); rr.Header().Get("Content-Type") != "image/png" || rr.Header().Get("Content-Disposition") != "" {
		t.Fatalf("a PNG shows inline: %v", rr.Header())
	}
	if rr := get("Not.A-Valid_ID"); rr.Code != 404 {
		t.Fatalf("bad ids are refused, got %d", rr.Code)
	}
	if rr := get("../../etc"); rr.Code == 200 { // the router cleans the path and redirects away
		t.Fatalf("a dotted path must not be served")
	}
}

func TestVideosAreServedForPlaying(t *testing.T) {
	a := &App{sessions: NewSessionStore(t.TempDir())}
	mp4 := append([]byte("\x00\x00\x00\x18ftypisom\x00\x00\x02\x00isommp41"), make([]byte, 1000)...)
	webm := append([]byte("\x1A\x45\xDF\xA3\x9F\x42\x86\x81\x01"), make([]byte, 100)...)
	page := []byte(`<html><script>fetch("/api/quit",{method:"POST",headers:{"X-Chimera":"1"}})</script></html>`)
	fm, _ := a.sessions.SaveFile("abc123", "clip.mp4", "video/mp4", mp4)
	fw, _ := a.sessions.SaveFile("abc123", "clip.webm", "video/webm", webm)
	fp, _ := a.sessions.SaveFile("abc123", "page.mp4", "video/mp4", page)
	mux := http.NewServeMux()
	a.fileRoutes(mux)
	get := func(id, rng string) *httptest.ResponseRecorder {
		rr := httptest.NewRecorder()
		req := httptest.NewRequest("GET", "/api/files/abc123/"+id, nil)
		if rng != "" {
			req.Header.Set("Range", rng)
		}
		mux.ServeHTTP(rr, req)
		return rr
	}
	for _, c := range []struct {
		id, mime string
		size     int
	}{{fm.ID, "video/mp4", len(mp4)}, {fw.ID, "video/webm", len(webm)}} {
		rr := get(c.id, "")
		h := rr.Header()
		if rr.Code != 200 || h.Get("Content-Type") != c.mime || h.Get("Content-Disposition") != "" || h.Get("Accept-Ranges") != "bytes" ||
			!strings.Contains(h.Get("Content-Security-Policy"), "sandbox") || h.Get("X-Content-Type-Options") != "nosniff" || rr.Body.Len() != c.size {
			t.Fatalf("a video plays inline: %d %v (%d bytes)", rr.Code, h, rr.Body.Len())
		}
	}
	// a player asks for parts of the file to start, and to seek
	rr := get(fm.ID, "bytes=100-199")
	if rr.Code != 206 || rr.Header().Get("Content-Range") != fmt.Sprintf("bytes 100-199/%d", len(mp4)) || rr.Body.Len() != 100 ||
		rr.Header().Get("Content-Type") != "video/mp4" || !strings.Contains(rr.Header().Get("Content-Security-Policy"), "sandbox") {
		t.Fatalf("a range of a video: %d %v (%d bytes)", rr.Code, rr.Header(), rr.Body.Len())
	}
	// what a file is goes by its bytes, not by its name or what its Head said
	if rr := get(fp.ID, ""); rr.Header().Get("Content-Type") != "application/octet-stream" || rr.Header().Get("Content-Disposition") != "attachment" {
		t.Fatalf("a page called .mp4 must download, never render: %v", rr.Header())
	}
}

func TestCollectPluginFilesRefusesSymlinkedFolders(t *testing.T) {
	root := t.TempDir()
	out, secret := filepath.Join(root, "out"), filepath.Join(root, "private")
	os.MkdirAll(out, 0o755)
	os.MkdirAll(secret, 0o755)
	os.WriteFile(filepath.Join(secret, "id_rsa"), []byte("key"), 0o600)
	if err := os.Symlink(secret, filepath.Join(out, "link")); err != nil {
		t.Skip(err)
	}
	var po pluginOutput
	json.Unmarshal([]byte(`{"ok":true,"files":[{"path":"link/id_rsa"}]}`), &po)
	if files, err := collectPluginFiles(out, po); err == nil {
		t.Fatalf("read %s through a symlinked folder", files[0].Name)
	}
	// with no list, only regular files at the top are taken (the link is not)
	if files, err := collectPluginFiles(out, pluginOutput{OK: true}); err != nil || len(files) != 0 {
		t.Fatalf("got %v %v", files, err)
	}
}

func TestPluginRatingsNeedARealRun(t *testing.T) {
	h, asker := testHubWithPlugins(t, shadowPlugin)
	worker := h.st.Devices["w"]
	post := func(d *hubDevice, body string) {
		rr := httptest.NewRecorder()
		req := httptest.NewRequest("POST", "/v1/feedback", strings.NewReader(body))
		h.handleFeedback(rr, req, d)
	}
	for i := 0; i < 3; i++ { // ratings out of nowhere don't count
		post(asker, `{"rating":1,"plugin":"perspective-shadow","response":"x"}`)
		post(asker, `{"rating":1,"plugin":"perspective-shadow","step_id":"made-up","response":"x"}`)
	}
	if e := h.pluginEntryLocked("perspective-shadow"); e.Rated != 0 || e.Status == "flagged" {
		t.Fatalf("forged ratings counted: %+v", e)
	}
	st := &hubStep{ID: "s1", Kind: "run_plugin", Plugin: "perspective-shadow", RequesterOwner: "Sam", Files: []StepFile{{Name: "a.png"}}}
	h.pluginStepDoneLocked(st, worker, "done")
	post(worker, `{"rating":5,"plugin":"perspective-shadow","step_id":"s1","response":"x"}`) // not the asker
	post(asker, `{"rating":4,"plugin":"perspective-shadow","step_id":"s1","response":"x"}`)
	post(asker, `{"rating":4,"plugin":"perspective-shadow","step_id":"s1","response":"x"}`) // only once
	if e := h.pluginEntryLocked("perspective-shadow"); e.Rated != 1 || e.Stars != 4 {
		t.Fatalf("want exactly the asker's one rating: %+v", e)
	}
}

func TestPluginEntriesOwnedAndCapped(t *testing.T) {
	h, _ := testHubWithPlugins(t, shadowPlugin)
	e := h.pluginEntryLocked("perspective-shadow")
	e.Status = "verified"
	// another member claims a newer version of the same id: the entry isn't rewritten
	evil := shadowPlugin
	evil.Version, evil.Summary = "9.9.9", "totally different"
	other := &hubDevice{ID: "x", Name: "Other", Owner: "Mallory", online: true, lastSeen: time.Now(),
		profile: DeviceProfile{Plugins: []PluginInfo{evil}}}
	h.syncPluginEntriesLocked(other)
	if e.Version != "0.1.0" || e.Status != "verified" || e.Summary == "totally different" {
		t.Fatalf("a stranger rewrote the entry: %+v", e)
	}
	// a flood of made-up plugins stops at the cap
	var many []PluginInfo
	for i := 0; i < maxPluginEntries+50; i++ {
		many = append(many, PluginInfo{ID: fmt.Sprintf("fake-%d", i), Name: "x", Version: "1", Have: true})
	}
	other.profile.Plugins = many
	h.syncPluginEntriesLocked(other)
	if n := h.pluginEntryCountLocked(); n != maxPluginEntries {
		t.Fatalf("want the cap of %d entries, got %d", maxPluginEntries, n)
	}
}

func TestPluginChargeUsesTheHubsClock(t *testing.T) {
	h, _ := testHubWithPlugins(t, shadowPlugin)
	worker := h.st.Devices["w"]
	st := &hubStep{ID: "s2", Kind: "run_plugin", Plugin: "perspective-shadow", RequesterOwner: "Sam",
		AssignedAt: time.Now().Add(-60 * time.Second), Stats: ChatStats{TotalDuration: int64(365 * 24 * time.Hour)}}
	h.st.Balances[ownerKey("Sam")] = 100
	credits, free := h.chargeLocked(st, worker)
	if free || credits < 1.9 || credits > 2.2 {
		t.Fatalf("a year reported, a minute seen: want about 2 credits, got %v", credits)
	}
}

func TestPluginReadPathsMustBeSpecific(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	inside := filepath.Join(home, "Desktop", "Perspective")
	data := filepath.Join(home, "Library", "Chimera")
	own := filepath.Join(data, "plugins", "x")
	for _, d := range []string{inside, own, filepath.Join(data, "sessions")} {
		os.MkdirAll(d, 0o755)
	}
	os.WriteFile(filepath.Join(data, "config.json"), []byte("{}"), 0o600)
	got := pluginReadPaths("x", []string{"/", "/Users", "/home", "/root", "/Users/someone", "/home/someone", home, home + "/",
		filepath.Dir(home), data, filepath.Join(data, "config.json"), filepath.Join(data, "sessions"), filepath.Join(own, "models"),
		inside, "/Users/Shared/Models", "/opt/tool", "relative/path", " "}, data, own)
	want := []string{filepath.Join(own, "models"), inside, "/Users/Shared/Models", "/opt/tool"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("only specific folders outside the data folder (or in the plugin's own) may be read:\n got %q\nwant %q", got, want)
	}
}

func TestBwrapHidesTheDataFolderAfterTheReads(t *testing.T) {
	data := "/srv/chimera"
	plug, run := data+"/plugins/x", data+"/plugin-runs/x-1"
	argv := strings.Join(bwrapArgs("bwrap", "python3", []string{"run.py"}, []string{"/srv", plug, "/usr"}, []string{run}, []string{data}, false, false), " ")
	order := []string{"--tmpfs /home", "--ro-bind /srv /srv", "--ro-bind /usr /usr", "--tmpfs " + data, "--ro-bind " + plug + " " + plug, "--bind " + run + " " + run, "--chdir " + run + " -- python3 run.py"}
	at := -1
	for _, o := range order {
		i := strings.Index(argv, o)
		if i <= at {
			t.Fatalf("bwrap mounts out of order at %q (a folder the plugin reads contains the data folder):\n%s", o, argv)
		}
		at = i
	}
	if strings.Count(argv, "--ro-bind /srv ") != 1 || strings.Count(argv, "--ro-bind "+plug) != 1 {
		t.Fatalf("each folder is bound once:\n%s", argv)
	}
}

// A Head that talks to a server on this computer gets loopback only on macOS,
// and keeps the network namespace under bubblewrap; everything else stays shut.
func TestLocalhostNetworkSandbox(t *testing.T) {
	p := macPluginSandboxProfile("/usr/bin/python3", nil, []string{t.TempDir()}, nil, pluginNet{Local: true})
	if !strings.Contains(p, "(deny network*)") || !strings.Contains(p, `(allow network-outbound (remote ip "localhost:*"))`) || strings.Contains(p, `(allow network* (local ip`) {
		t.Fatalf("macOS profile should deny the network then allow localhost only:\n%s", p)
	}
	off := macPluginSandboxProfile("/usr/bin/python3", nil, []string{t.TempDir()}, nil, pluginNet{})
	if strings.Contains(off, "localhost") {
		t.Fatalf("a Head without network: localhost must get no loopback rule:\n%s", off)
	}
	argv := strings.Join(bwrapArgs("bwrap", "python3", []string{"run.py"}, nil, []string{t.TempDir()}, nil, true, false), " ")
	if !strings.Contains(argv, "--unshare-all --die-with-parent --new-session --share-net") {
		t.Fatalf("bwrap should share the network for a localhost Head: %s", argv)
	}
	plain := strings.Join(bwrapArgs("bwrap", "python3", []string{"run.py"}, nil, []string{t.TempDir()}, nil, false, false), " ")
	if strings.Contains(plain, "--share-net") {
		t.Fatalf("bwrap must not share the network for an ordinary Head: %s", plain)
	}
}

// Words-only requests keep the words that name what a Head makes; with a picture
// attached those words are noise.
func TestPluginTermsWithAndWithoutInput(t *testing.T) {
	with := strings.Join(pluginTerms("add a shadow to this picture", true), " ")
	if strings.Contains(with, "picture") || !strings.Contains(with, "shadow") {
		t.Fatalf("with a picture, 'picture' is noise: %q", with)
	}
	without := strings.Join(pluginTerms("generate an image of a red car", false), " ")
	if !strings.Contains(without, "image") || !strings.Contains(without, "generate") {
		t.Fatalf("without a picture, 'image' is the point: %q", without)
	}
}

// A 3D-mesh Head's .glb must survive the asker's "does it make what it said" filter: by bytes
// alone a GLB is just octet-stream, so the name's extension has to count.
func TestMeshFilesKeepTheirType(t *testing.T) {
	glb := append([]byte("glTF\x02\x00\x00\x00"), make([]byte, 64)...)
	if m := sniffMIME("mesh.glb", glb); m != "model/gltf-binary" {
		t.Fatalf("sniffMIME(mesh.glb) = %q", m)
	}
	if !acceptsType([]string{"model/gltf-binary"}, sniffMIME("mesh.glb", glb)) {
		t.Fatal("a Head that produces model/gltf-binary should keep its .glb")
	}
	if acceptsType([]string{"model/gltf-binary"}, sniffMIME("mesh.glb", []byte("\x89PNG\r\n\x1a\n"))) {
		t.Fatal("a PNG claiming to be a mesh must still be refused")
	}
	// By its letters an SVG is text: a tracing Head's drawing was left out for that (Dec 26 2026).
	svg := []string{"image/png", "image/svg+xml"}
	if !acceptsType(svg, sniffMIME("sign.SVG", []byte("<?xml version='1.0'?>\n<svg viewBox='0 0 9 9'/>"))) {
		t.Error("a Head that produces image/svg+xml should keep its .svg")
	}
	for _, not := range [][2]string{{"sign.svg", "a sign, in words"}, {"sign.svg", "<html><svg/></html>"}, {"notes.txt", "<svg/>"}} {
		if m := sniffMIME(not[0], []byte(not[1])); acceptsType(svg, m) {
			t.Errorf("%s holding %q counts as %s", not[0], not[1], m)
		}
	}
}

// Asking for someone else's Head never uses the asker's GPU: the asker leaves
// the options out and the computer running the Head reads them from the words.
func TestOptionsAreLeftForTheHeadsComputer(t *testing.T) {
	img := `{"name":"a.png","data_base64":"iVBORw0K"}`
	in, text, ok := optionsWanted([]byte(`{"request":"light from the left","return":"files","image":` + img + `}`))
	if !ok || text != "light from the left" || string(in["image"]) != img {
		t.Fatalf("an input without options needs them read: %v %q %v", in, text, ok)
	}
	if _, _, ok := optionsWanted([]byte(`{"options":{},"request":"light from the left"}`)); ok {
		t.Fatal("an older asker sends options; they're run as they are")
	}
	if _, _, ok := optionsWanted([]byte(`not json`)); ok {
		t.Fatal("input that isn't an object is run as it is")
	}
	// A Head with no options schema gets an empty options object, the picture untouched, and no model is asked.
	a := &App{tools: NewToolScanner(nil)}
	a.tools.plugins["x"] = &installedPlugin{Manifest: PluginManifest{ID: "x", Name: "X"}, Probe: pluginProbe{Have: true}}
	out, note, _ := a.withPluginOptions(context.Background(), "x", []byte(`{"request":"hi","image":`+img+`}`), false, func(string) {
		t.Fatal("no schema, nothing to read")
	})
	var got map[string]json.RawMessage
	if json.Unmarshal(out, &got) != nil || string(got["options"]) != "{}" || string(got["image"]) != img || note != "" {
		t.Fatalf("got %s (note %q)", out, note)
	}
}

// Work for someone else's Head (the "should a Head do this?" check) can't land on
// the asking computer, even when that computer lends the fastest model.
func TestNotHereStepsSkipTheAsker(t *testing.T) {
	h := NewHub(filepath.Join(t.TempDir(), "hub.json"), 0)
	fast := []ModelInfo{{Name: "fast:1b", ParamsB: 1, Loaded: true, TokS: 200}}
	asker := &hubDevice{ID: "a", Name: "Laptop", Owner: "Sam", online: true, lending: true, ollamaOK: true, lastSeen: time.Now(), slots: 1, models: fast}
	h.st.Devices["a"] = asker
	submit := func(body string) *httptest.ResponseRecorder {
		rr := httptest.NewRecorder()
		h.handleSubmit(rr, httptest.NewRequest("POST", "/v1/steps", strings.NewReader(body)), asker)
		return rr
	}
	gate := `{"messages":[{"role":"user","content":"Should this tool handle the request?"}],"prefer":"fastest","not_here":true}`
	if rr := submit(gate); rr.Code != 409 {
		t.Fatalf("only the asker lends: want 409 so it isn't run there, got %d %s", rr.Code, rr.Body)
	}
	worker := &hubDevice{ID: "w", Name: "Studio Mac", Owner: "Alex", online: true, lending: true, ollamaOK: true, lastSeen: time.Now(), slots: 1,
		models: []ModelInfo{{Name: "slow:8b", ParamsB: 8, TokS: 20}}}
	h.st.Devices["w"] = worker
	rr := submit(gate)
	var out struct{ ID string }
	if rr.Code != 200 || json.Unmarshal(rr.Body.Bytes(), &out) != nil {
		t.Fatalf("another device lends: want it queued, got %d %s", rr.Code, rr.Body)
	}
	st := h.steps[out.ID]
	if _, _, ok := h.fits(asker, st); ok {
		t.Fatal("the asker must never run a not_here step")
	}
	if _, _, ok := h.fits(worker, st); !ok {
		t.Fatal("the other device should run it")
	}
	rr = submit(`{"messages":[{"role":"user","content":"hi"}],"prefer":"fastest"}`)
	json.Unmarshal(rr.Body.Bytes(), &out)
	if _, _, ok := h.fits(asker, h.steps[out.ID]); !ok {
		t.Fatal("an ordinary chat may still run on the asker's own fastest model")
	}
}

// The Head's computer sends the options it read as a note: the asker sees it,
// a reconnect replays it, and a retry elsewhere starts without it.
func TestWorkerNoteReachesTheAsker(t *testing.T) {
	h, asker := testHubWithPlugins(t, shadowPlugin)
	worker := h.st.Devices["w"]
	st := &hubStep{ID: "s1", Kind: "run_plugin", Plugin: "perspective-shadow", RequesterID: asker.ID, RequesterOwner: asker.Owner,
		Status: "assigned", Assigned: worker.ID, Attempts: 1, Exclude: map[string]bool{}, subs: map[chan hubEvent]struct{}{}}
	h.steps[st.ID] = st
	ch := make(chan hubEvent, 8)
	st.subs[ch] = struct{}{}
	req := httptest.NewRequest("POST", "/v1/steps/s1/progress", strings.NewReader(`{"note":"Options from your request: style left."}`))
	req.SetPathValue("id", "s1")
	h.handleProgress(httptest.NewRecorder(), req, worker)
	select { // emit is synchronous: the note is already in the channel or never comes
	case ev := <-ch:
		if ev.Type != "note" || ev.Reason != "Options from your request: style left." {
			t.Fatalf("the asker should get the note: %+v", ev)
		}
	default:
		t.Fatal("no note reached the asker")
	}
	if r := h.replayLocked(st); len(r) < 2 || r[1].Type != "note" {
		t.Fatalf("a reconnect replays the note after the assignment: %+v", r)
	}
	h.requeueLocked(st, "worker went away", true)
	for _, ev := range h.replayLocked(st) {
		if ev.Type == "note" {
			t.Fatal("a retry on another computer starts without the old note")
		}
	}
}

// What a person reads calls them Heads, whatever the code says.
func TestAPersonReadsOfHeads(t *testing.T) {
	h, asker := testHubWithPlugins(t, shadowPlugin)
	step := func(id, target string, private bool) *hubStep {
		return &hubStep{ID: "s1", Kind: "run_plugin", Plugin: id, Target: target, Private: private, RequesterID: asker.ID,
			RequesterOwner: asker.Owner, Exclude: map[string]bool{}, subs: map[chan hubEvent]struct{}{}}
	}
	a := NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:1")
	a.updateConfig(func(c *Config) { c.DeviceName = "Laptop" })
	installHead(t, a, "paints", "Paints", false)
	unnamed := step("paints", "", false)
	h.assignLocked(unnamed, h.st.Devices["w"], "")
	_, unwritten := collectPluginFiles(t.TempDir(), pluginOutput{Files: []struct {
		Path string `json:"path"`
		Name string `json:"name"`
	}{{Path: "a.png"}}})
	for _, c := range []struct{ got, want string }{
		{h.runnableLocked(step("paints", "", false)), "No device with the paints Head is lending right now."},
		{h.runnableLocked(step("paints", "", true)), "None of your own devices with the paints Head is lending right now."},
		{h.runnableLocked(step("paints", "w", false)), "Studio Mac can't run the paints Head."},
		{unnamed.RunModel, "paints Head"},
		{a.runPlugin(context.Background(), "s1", "words", nil, nil).Error, "The words Head can't run on Laptop."},
		{a.runPlugin(context.Background(), "s1", "paints", make([]byte, pluginInputMax+1), nil).Error, "The input is too large for a Head."},
		{fmt.Sprint(unwritten), "the Head didn't write a.png"},
	} {
		if c.got != c.want {
			t.Errorf("it says %q, not %q", c.got, c.want)
		}
	}
}

// On Windows a Head's Python reads its job in the PC's own code page. What Chimera writes there means the same in any of
// them: words with an accent, a curly quote, Japanese or an emoji are neither garbled nor the end of the read.
func TestAHeadReadsItsJobInAnyCodePage(t *testing.T) {
	if findPython() == "" || !canSandbox() {
		t.Skip("runs a Head")
	}
	t.Setenv("HOME", t.TempDir())
	a := NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:1")
	dir := filepath.Join(a.dataDir, "plugins", "repeats")
	os.MkdirAll(dir, 0o755)
	os.WriteFile(filepath.Join(dir, "plugin.json"), []byte(`{"chimera_plugin": 1, "id": "repeats", "name": "Repeats", "version": "1.0.0", "summary": "says it again",
		"optional_input": true, "accepts": ["image/png"], "produces": ["image/png"], "entry": "run.py", "interpreter": "python3"}`), 0o644)
	os.WriteFile(filepath.Join(dir, "run.py"), []byte(`
import json, sys
if "--probe" in sys.argv:
    print(json.dumps({"have": True}))
    sys.exit(0)
raw, said = sys.stdin.buffer.read(), []
for page in ("cp1252", "cp932", "utf-8"):  # a PC in Spain, one in Japan, and a Mac
    try:
        said.append(json.loads(raw.decode(page))["request"])
    except ValueError as e:
        said.append(str(e))
print(json.dumps({"ok": True, "summary": json.dumps(said)}))
`), 0o644)
	a.tools.scan()
	words := "Ángel’s “bär” C:\\new \"ñ\" 日本語 🎸 \u2028 <b>"
	in, _ := json.Marshal(map[string]any{"request": words})
	res := a.runPlugin(context.Background(), "s1", "repeats", in, nil)
	var said []string
	if !res.OK || json.Unmarshal([]byte(res.Summary), &said) != nil || len(said) != 3 {
		t.Fatalf("%+v", res)
	}
	for i, page := range []string{"Spain", "Japan", "a Mac"} {
		if said[i] != words {
			t.Errorf("in %s it reads %q, not %q", page, said[i], words)
		}
	}
	for _, c := range [][2]string{{`{"a": "b"}`, `{"a": "b"}`}, {"", ""}, {"é", `\u00e9`}, {"a\xffb🎸", `a\ufffdb\ud83c\udfb8`}} {
		if got := string(asciiJSON([]byte(c[0]))); got != c[1] {
			t.Errorf("%q is written %q, not %q", c[0], got, c[1])
		}
	}
}

// A not_here request (the gate for someone else's Head) never runs on this
// computer: out of a network, or refused by the hub, it fails instead of
// falling back to this computer's own model. (This App has no Ollama, so a
// fallback would crash the test.)
func TestNotHereNeverRunsOnThisComputer(t *testing.T) {
	a := &App{}
	ev := a.runPrompt(context.Background(), submitReq{Messages: []ChatMessage{{Role: "user", Content: "Should this tool handle the request?"}}, NotHere: true},
		func(ev genEvent) { t.Fatalf("nothing may run here: %+v", ev) }, nil)
	if ev.Type != "error" {
		t.Fatalf("want an error, got %+v", ev)
	}
}

// A worker older than 0.6.1 doesn't read options the asker left out; the asker is told
// the Head ran on its defaults. A current worker gets no such note.
func TestOlderWorkerIsNamedWhenItCantReadOptions(t *testing.T) {
	h, asker := testHubWithPlugins(t, shadowPlugin)
	worker := h.st.Devices["w"]
	step := func() *hubStep {
		return &hubStep{ID: "s1", Kind: "run_plugin", Plugin: "perspective-shadow", RequesterID: asker.ID, RequesterOwner: asker.Owner,
			optionsLeft: true, Exclude: map[string]bool{}, subs: map[chan hubEvent]struct{}{}}
	}
	worker.appVer = "0.6.0"
	st := step()
	h.assignLocked(st, worker, "")
	if !strings.Contains(st.Note, "Studio Mac runs an older Chimera") {
		t.Fatalf("want a note naming the old worker, got %q", st.Note)
	}
	worker.appVer = Version
	st = step()
	h.assignLocked(st, worker, "")
	if st.Note != "" {
		t.Fatalf("a current worker reads the options itself: %q", st.Note)
	}
}

// Reading options picks the model that answers soonest, the hub's "fastest":
// with speeds unknown that's the small one, and a loaded model beats loading one.
func TestOptionsModelIsTheSoonestToAnswer(t *testing.T) {
	big := ModelInfo{Name: "big:14b", ParamsB: 14, SizeBytes: 9e9}
	small := ModelInfo{Name: "small:3b", ParamsB: 3, SizeBytes: 2e9}
	if m, _ := fastestChatModel([]ModelInfo{big, small}); m.Name != "small:3b" {
		t.Fatalf("unknown speeds: want the small model, got %s", m.Name)
	}
	big.Loaded = true
	if m, _ := fastestChatModel([]ModelInfo{small, big}); m.Name != "big:14b" {
		t.Fatalf("an already loaded model answers sooner than one that must load: got %s", m.Name)
	}
	if _, ok := fastestChatModel([]ModelInfo{{Name: "nomic-embed-text", SizeBytes: 3e8}}); ok {
		t.Fatal("an embedding model can't read options")
	}
}

// A request from a phone has curly quotes and letters like ü in it. A Head gets them as they are, and so does a Python it
// starts itself, also on a computer that takes a pipe's letters for others (Windows does; here an old locale does).
func TestAHeadGetsEveryLetter(t *testing.T) {
	if runtime.GOOS == "windows" || findPython() == "" || !canSandbox() {
		t.Skip("runs a stand-in Head in a sandbox")
	}
	t.Setenv("LC_ALL", "en_US.ISO8859-1")
	a := NewApp(t.TempDir(), 0, 0, "")
	writeStandInHead(t, a.dataDir, "reader", `import json, subprocess, sys
if "--probe" in sys.argv:
    print(json.dumps({"have": True, "caps": [], "missing": []}))
    sys.exit(0)
given = json.load(sys.stdin)["prompt"]
more = subprocess.run([sys.executable, "-c", "import sys; print(ascii(sys.stdin.read()))"], input=given.encode("utf-8"), stdout=subprocess.PIPE).stdout.decode()
print(json.dumps({"ok": True, "summary": ascii(given) + " | " + more.strip(), "files": []}))
`)
	manifest := filepath.Join(a.dataDir, "plugins", "reader", "plugin.json")
	b, err := os.ReadFile(manifest)
	if err != nil {
		t.Fatal(err)
	}
	putFile(t, manifest, strings.Replace(string(b), `"entry":`, `"env":["LC_ALL"],"entry":`, 1))
	a.tools.scan()
	const said, got = "make “robot” für Zoë", `'make \u201crobot\u201d f\xfcr Zo\xeb'`
	in, _ := json.Marshal(map[string]any{"prompt": said, "options": map[string]any{}})
	if res := a.runPlugin(context.Background(), "s1", "reader", in, nil); !res.OK || res.Summary != got+" | "+got {
		t.Errorf("it got %q (%s)", res.Summary, res.Error)
	}
}
