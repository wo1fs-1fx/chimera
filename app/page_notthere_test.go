package main

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// A file a page asks for that isn't there is told with those that are and have a name like it; one that's there under
// another folder too; and what the page writes into the console of it goes without the address it was played at.
func TestAFileThatIsntThereIsToldWithThoseThatAre(t *testing.T) {
	if chromePath() == "" {
		t.Skip("no Chrome here")
	}
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "assets"), 0o755)
	for _, f := range []string{"assets/crocodile.glb", "assets/potions.glb", "assets/desk.glb", "assets/slabs.jpg", "assets/slabs-rough.jpg"} {
		os.WriteFile(filepath.Join(dir, f), []byte("x"), 0o644)
	}
	page := `<!doctype html><html><body><p>Things</p><script>
for (const f of ["assets/croc.glb", "assets/potion.glb?v=2", "desk.glb", "assets/wardrobe.glb"])
  fetch(f).then((r) => { if (!r.ok) console.error(f + " couldn't be loaded: fetch for " + r.url + " gave " + r.status); });
</script></body></html>`
	pc := playPage(t.Context(), page, dir, false)
	for _, want := range []string{"`assets/croc.glb`: not in the chat's folder (404), which has `assets/crocodile.glb`", "`assets/potion.glb?v=2`: not in the chat's folder (404), which has `assets/potions.glb`",
		"`desk.glb`: not in the chat's folder (404), which has `assets/desk.glb`", "`assets/wardrobe.glb`: not in the chat's folder (404)"} {
		if !slices.ContainsFunc(pc.Problems, func(p string) bool { return strings.HasSuffix(p, want) }) {
			t.Errorf("it isn't told %q:\n%s", want, strings.Join(pc.Problems, "\n"))
		}
	}
	if len(pc.Problems) != 4 || strings.Contains(strings.Join(pc.Problems, ""), "127.0.0.1") {
		t.Errorf("each once, and with no address nobody knows:\n%s", strings.Join(pc.Problems, "\n"))
	}
	// What the page says besides is kept, without that address.
	other := `<!doctype html><html><body><p>Things</p><script>
fetch("assets/croc.glb").then((r) => { if (!r.ok) console.error("no crocodile (assets/croc.glb), so the swamp stays empty"); console.error("asked at " + r.url); });
</script></body></html>`
	if pc := playPage(t.Context(), other, dir, false); len(pc.Problems) != 3 || !strings.Contains(strings.Join(pc.Problems, "\n"), "so the swamp stays empty") || !strings.Contains(strings.Join(pc.Problems, "\n"), "asked at assets/croc.glb (") {
		t.Errorf("what else it says:\n%s", strings.Join(pc.Problems, "\n"))
	}
	failed := []string{"`assets/croc.glb`: not in the chat's folder (404)", "https://cdn.example/x.js: net::ERR_FAILED"}
	for said, only := range map[string]bool{"assets/croc.glb couldn't be loaded: 404": true, "Failed to load assets/croc.glb": true, "GET assets/croc.glb 404 (Not Found)": true, "assets/croc.glb has no Idle": false,
		"assets/desk.glb couldn't be loaded": false, "404": false, "https://cdn.example/x.js couldn't be loaded": false} {
		if onlyOfFiles(said, failed) != only {
			t.Errorf("%q says no more than that: %v", said, !only)
		}
	}
	// One that's there and isn't given: a link out of the folder, or a hidden one. What lies outside isn't spoken of.
	outside := t.TempDir()
	if err := errors.Join(os.WriteFile(filepath.Join(outside, "moon.glb"), []byte("x"), 0o644), os.Symlink(outside, filepath.Join(dir, "attic"))); err != nil {
		t.Fatal(err)
	}
	for ask, want := range map[string]string{"attic/moon.glb": "refused (404): it's hidden, or reached by a link that leads out of the chat's folder", "attic/sun.glb": "not in the chat's folder (404)", "../" + filepath.Base(outside) + "/moon.glb": "not in the chat's folder (404)"} {
		if why := (&pageLog{base: "http://x/", folder: dir}).notThere("http://x/" + ask); why != want {
			t.Errorf("%s: %s", ask, why)
		}
	}
	// With nothing to compare with it's said as ever.
	for _, l := range []*pageLog{{base: "http://x/"}, {base: "http://x/", folder: t.TempDir()}, {folder: dir}} {
		if why := l.notThere("http://x/assets/croc.glb"); why != "not in the chat's folder (404)" {
			t.Errorf("%+v: %s", l.folder, why)
		}
	}
}
