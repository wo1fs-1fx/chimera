package main

// asset_tools_chimera3d.go: Chimera3D Studio, from the Models page's Picture and 3D tools. It's what Edit on a 3D model
// opens (edit3d.go), and what the models' own Chimera3D tool runs (apps/chimera3d). Without it someone had to copy it
// from GitHub and run its install script in a terminal; one click does the same:
//
//   - its code at one commit, from its own page on GitHub, known by the sum of its files;
//   - a Python 3.12 of its own, made by Chimera's uv, with the four packages it works with, each held to its hash
//     (asset_tools_chimera3d.txt). Left out is onnxruntime, which only its photo to 3D uses: Chimera asks that of the
//     Hunyuan3D and TRELLIS Heads.
//
// It's all put together beside its place, started once to see that it works, and only then moved in: there's never half
// a Chimera3D there, and an older one goes on working until the newer one does. Its place is
// ~/chimera-tools/Chimera3D, the first one Edit looks in. A folder there without Chimera's mark is the person's own:
// it's used when it works, and never touched.
//
// Chimera3D is under the GNU GPL 3.0. Chimera carries none of it: it's downloaded from its own page when the person asks
// for it, and runs as a program of its own.

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	c3dRepo = "wo1fs-1fx/chimera3D"
	// The newest of its scene-check branch. Its main branch has no tools for skeletons and drops a character's.
	c3dCommit = "b723fad407216324321c4e2c7849a111e9d8753f"
	// The whole version, so that its Python is named by it. Asked for "3.12", uv leads there through a link of its own,
	// which the fence a model's call runs in doesn't show.
	c3dPython = "3.12.15"

	c3dDownload = 60_000_000  // at most: with uv and a Python, which are often there already
	c3dRoom     = 140_000_000 // besides
)

// c3dTree is the sum of that commit's files (treeSum; tests stand in their own).
var c3dTree = "86fe060ffc27dd807683748992880a08703a21ef9b520a12163f4d809635c744"

//go:embed asset_tools_chimera3d.txt
var c3dPackages string

var chimera3dSpec = assetToolSpec{ID: "chimera3d", Name: "Chimera3D Studio", SizeGB: 0.2, Anywhere: true, From: "GitHub and the Python package index",
	What:    "Puts Edit on every 3D model in a chat and on the shelf: turn it, resize it, cut it, recolour it or fit a character's bones, and your version goes wherever the model is used. Models with tools can look at 3D models and change them with it too.",
	License: "Chimera3D is free software, under the GNU GPL 3.0. Chimera downloads it from its own page on GitHub, and starts it as a program of its own.",
	WhyNot:  c3dUnsupported, Now: (*App).c3dNow}

// c3dUnsupported says why Chimera can't install Chimera3D on this computer ("" when it can).
func c3dUnsupported() string {
	if assetPlatform == "darwin/arm64" || assetOnPC() {
		return ""
	}
	return "Chimera installs Chimera3D on Macs with Apple silicon and on Windows and Linux PCs with Intel or AMD processors. Here, its own page says how: github.com/" + c3dRepo + "."
}

// c3d is where Chimera puts its Chimera3D.
func (p assetToolPaths) c3d() string { return filepath.Join(p.home, "chimera-tools", "Chimera3D") }

// c3dBeside is a folder of the install's own beside its place, hidden and under a name nobody gives a folder: one called
// Chimera3D.old may well be the person's.
func (p assetToolPaths) c3dBeside(what string) string {
	return filepath.Join(filepath.Dir(p.c3d()), ".chimera3d-"+what)
}

func c3dMark(dir string) string { return filepath.Join(dir, ".chimera-code") }

// c3dWant is what the mark of the one this Chimera installs says: the sums of its code and of its packages' list.
func c3dWant() string { return c3dTree + " " + shortSum([]byte(c3dPackages)) }

// c3dOurs says whether the Chimera3D in dir is one that Chimera put there, by its mark, and whether it's the one this
// Chimera would put there.
func c3dOurs(dir string) (ours, newest bool) {
	if st, err := os.Lstat(dir); err != nil || !st.IsDir() { // a link is somebody's own doing
		return false, false
	}
	b, err := os.ReadFile(c3dMark(dir))
	if err != nil {
		return false, false
	}
	return true, strings.TrimSpace(string(b)) == c3dWant()
}

// c3dUsed is the Chimera3D that Edit uses ("" and why, when there's none), and whether that's the one Chimera put in
// its place.
func (a *App) c3dUsed(p assetToolPaths) (home, why string, ours, newest bool) {
	if a.edit3d == nil {
		return "", "there's no Edit here", false, false
	}
	if home, _, why = a.edit3d.find(); why == "" && resolved(home) == resolved(p.c3d()) {
		ours, newest = c3dOurs(p.c3d())
	}
	return home, why, ours, newest
}

// c3dNow is what its row says of it: whether it's ready, and which one that is, or what's in the way.
func (a *App) c3dNow() (ready bool, note string) {
	p := a.assetToolPaths()
	home, why, ours, newest := a.c3dUsed(p)
	switch {
	case why != "":
		return false, a.c3dInTheWay(p)
	case !ours:
		return true, "Chimera uses your own, in " + tildePath(home) + "."
	case !newest:
		return true, "This Chimera has a newer one. Yours works as it is until then."
	}
	return true, ""
}

// c3dInTheWay says why Chimera can't put its Chimera3D in its place ("" when it can): there's a folder that isn't
// Chimera's.
func (a *App) c3dInTheWay(p assetToolPaths) string {
	dir := p.c3d()
	if _, err := os.Lstat(dir); err != nil {
		return ""
	}
	if ours, _ := c3dOurs(dir); ours {
		return ""
	}
	if entries, err := os.ReadDir(dir); err == nil && len(entries) == 0 {
		return ""
	}
	if _, _, why := a.edit3d.find(); strings.Contains(why, tildePath(dir)+", but without") {
		return why // theirs, without the Python of its own: edit3d.go says what to do
	}
	return "There's a folder of your own at " + tildePath(dir) + ", where Chimera3D goes. Move it somewhere else, then install this."
}

// c3dNeed is what its install would add.
func (a *App) c3dNeed(p assetToolPaths) toolNeed {
	_, why, ours, newest := a.c3dUsed(p)
	switch {
	case why == "" && (!ours || newest), why != "" && a.c3dInTheWay(p) != "":
		return toolNeed{}
	case why == "":
		return toolNeed{parts: []string{"its newer version"}, bytes: 25_000_000, room: 90_000_000}
	}
	return toolNeed{parts: []string{"its code", "a small Python of its own"}, bytes: c3dDownload, room: c3dRoom}
}

// installChimera3D puts Chimera3D in its place, or a newer one in the place of an older one that Chimera put there.
func (t *AssetTools) installChimera3D(ctx context.Context, p assetToolPaths, r *assetJobRun) error {
	a, dir := t.app, p.c3d()
	if a.edit3d == nil {
		return errors.New("this Chimera has no Edit for it")
	}
	a.edit3d.forget()
	_, why, ours, newest := a.c3dUsed(p)
	if why == "" && (!ours || newest) {
		return nil
	}
	if inTheWay := a.c3dInTheWay(p); inTheWay != "" {
		return errors.New(strings.TrimSuffix(inTheWay, "."))
	}
	if ours, _ := c3dOurs(dir); ours && c3dChanged(dir) {
		return fmt.Errorf("the Chimera3D in %s was changed since Chimera put it there, so it was left as it is. Move it somewhere else, then try again", tildePath(dir))
	}
	uv, err := t.uvPath(ctx, p, r)
	if err != nil {
		return err
	}
	next := p.c3dBeside("new")
	if err := os.RemoveAll(next); err != nil { // half of one, from when Chimera ended in the middle
		return err
	}
	defer os.RemoveAll(next)
	t.setPhase(r, "Downloading Chimera3D (4 MB)")
	if err := fetchTree(ctx, codeloadBase+"/"+c3dRepo+"/tar.gz/"+c3dCommit, next, func(got string) error {
		if treeSum(got, nil) != c3dTree {
			return errors.New("what came isn't the version it should be, so it was thrown away (install again to fetch it again)")
		}
		return nil
	}); err != nil {
		return fmt.Errorf("Chimera3D: %w", err)
	}
	t.setPhase(r, "Setting up a Python "+c3dPython+" of its own")
	venv := filepath.Join(next, ".venv")
	if err := t.uvRun(ctx, uv, "venv", "--managed-python", "--python", c3dPython, "--relocatable", venv); err != nil {
		return fmt.Errorf("its Python couldn't be set up: %w", err)
	}
	t.setPhase(r, "Installing its Python packages: NumPy, Pillow, fontTools and Brotli (about 25 MB)")
	list := filepath.Join(venv, "chimera-packages.txt")
	if err := os.WriteFile(list, []byte(c3dPackages), 0o644); err != nil {
		return err
	}
	if err := t.uvRun(ctx, uv, "pip", "install", "--python", venvPython(next), "--require-hashes", "--only-binary", ":all:", "--no-deps", "--compile-bytecode", "-r", list); err != nil {
		return fmt.Errorf("its Python packages didn't install: %w", err)
	}
	t.setPhase(r, "Starting it once to check it")
	if err := a.c3dStarts(ctx, next); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fmt.Errorf("Chimera3D is downloaded, but it doesn't work here: %w", err)
	}
	if err := a.c3dSettings(dir, next); err != nil {
		return err
	}
	if err := os.WriteFile(c3dMark(next), []byte(c3dWant()+"\n"), 0o644); err != nil {
		return err
	}
	if err := a.c3dWhileClosed(ctx, func(s string) { t.setPhase(r, s) }, func() error { return c3dPutIn(next, dir, p.c3dBeside("before")) }); err != nil {
		return err
	}
	a.apps.forget() // the models' tool
	return nil
}

// c3dChanged says whether anything in the code of a Chimera3D that Chimera put there isn't as it was.
func c3dChanged(dir string) bool {
	b, _ := os.ReadFile(c3dMark(dir))
	was, _, _ := strings.Cut(strings.TrimSpace(string(b)), " ")
	return treeSum(dir, func(rel string, d os.DirEntry) bool {
		switch rel {
		case ".venv", ".chimera-code", "chimera3d.json":
			return true
		}
		return d.Name() == "__pycache__" || d.Name() == ".DS_Store" // (the Finder leaves one in every folder it has shown)
	}) != was
}

// c3dSettings writes Chimera3D's settings into next: what it keeps goes with Chimera's own files, not into a folder of
// its own in the home folder. The settings of the one it takes the place of stay as they are.
func (a *App) c3dSettings(old, next string) error {
	b, err := os.ReadFile(filepath.Join(old, "chimera3d.json"))
	if err != nil {
		set := map[string]string{"data_dir": filepath.Join(absPath(a.dataDir), "chimera3d")}
		if a.tools != nil {
			if blender := a.tools.Path("blender"); blender != "" { // for models only Blender can unpack
				set["blender"] = blender
			}
		}
		if b, err = json.MarshalIndent(set, "", " "); err != nil {
			return err
		}
	}
	return os.WriteFile(filepath.Join(next, "chimera3d.json"), b, 0o644)
}

// c3dStarts starts the Studio of the Chimera3D in home with a small model, as Edit does, and asks it what it has open.
// What it keeps this once goes away again: the model isn't among those opened last.
func (a *App) c3dStarts(ctx context.Context, home string) error {
	tmp, err := os.MkdirTemp("", "chimera-3d-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	set, _ := json.Marshal(map[string]string{"data_dir": tmp})
	model := filepath.Join(tmp, "check.stl")
	if err := errors.Join(os.WriteFile(model, []byte(c3dCheckModel), 0o644), os.WriteFile(filepath.Join(home, "chimera3d.json"), set, 0o644)); err != nil {
		return err
	}
	e := &Edit3D{a: a, dir: tmp, home: home, py: venvPython(home), foundAt: time.Now().Add(time.Hour), studioArgs: a.edit3d.studioArgs}
	if _, err := e.ensure(ctx, nil, model); err != nil {
		return err
	}
	defer e.stop()
	_, err = e.call(ctx, "GET", "/api/state", nil)
	return err
}

// c3dCheckModel is a pyramid of four sides, an STL written out.
const c3dCheckModel = `solid check
facet normal 0 0 -1
outer loop
vertex 0 0 0
vertex 0 1 0
vertex 1 0 0
endloop
endfacet
facet normal 0 -1 0
outer loop
vertex 0 0 0
vertex 1 0 0
vertex 0 0 1
endloop
endfacet
facet normal -1 0 0
outer loop
vertex 0 0 0
vertex 0 0 1
vertex 0 1 0
endloop
endfacet
facet normal 1 1 1
outer loop
vertex 1 0 0
vertex 0 1 0
vertex 0 0 1
endloop
endfacet
endsolid check
`

// c3dWhileClosed does something while nobody uses the Chimera3D in its place: no call of a model's is running, no model
// is open in Edit, and its Studio has stopped. It waits for that.
func (a *App) c3dWhileClosed(ctx context.Context, say func(string), do func() error) error {
	e := a.edit3d
	for {
		for said := false; e.View().Open > 0; said = true { // that may take hours: a model can use it meanwhile
			if !said {
				say("Waiting until the 3D model that's open in Edit is closed")
			}
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(time.Second):
			}
		}
		leave, ok := func() {}, true
		if a.apps != nil {
			if leave, ok = a.apps.turn(ctx.Done(), "chimera3d", func() { say("Waiting for a model that's using Chimera3D now") }); !ok {
				return ctx.Err()
			}
		}
		e.startMu.Lock() // no Edit can start the Studio while this is held
		if e.View().Open == 0 {
			defer leave()
			break
		}
		e.startMu.Unlock()
		leave()
	}
	defer e.startMu.Unlock()
	e.stop()
	defer e.forget()
	return do()
}

// c3dPutIn moves the new one into its place, and takes away the one that was there: Chimera's own, or an empty folder.
// old is where that one waits until the new one is in.
func c3dPutIn(next, dir, old string) error {
	if err := os.RemoveAll(old); err != nil {
		return err
	}
	had := false
	if fileExists(dir) {
		if err := stubborn(func() error { return os.Rename(dir, old) }); err != nil {
			return err
		}
		had = true
	}
	if err := stubborn(func() error { return os.Rename(next, dir) }); err != nil {
		if had {
			_ = os.Rename(old, dir)
		}
		return err
	}
	if err := os.RemoveAll(old); err != nil {
		log.Printf("asset tools: the Chimera3D that was there before stays at %s: %v", old, err)
	}
	return nil
}

// forget has Chimera3D looked for again the next time it's asked for, not half a minute after the last.
func (e *Edit3D) forget() {
	e.mu.Lock()
	e.foundAt = time.Time{}
	e.mu.Unlock()
}

// forget has the apps looked for again now, however short a while ago they were.
func (s *AppStore) forget() {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.looked = time.Time{}
	s.mu.Unlock()
	s.lookSoon(0)
}
