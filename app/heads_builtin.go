package main

// Heads built into Chimera (app/heads), installed by Chimera itself on a computer that can
// run them, the way its own skills are (skills.go): Mixxer's (app/heads/mixxer), on a Mac
// with the chimeraMX folder (its agent/toolkit) and the app built from it, so any chat in the
// pool can ask that Mac for a music visualizer, a song's tempo and key, its stems and the like.
// A built-in Head goes into the data folder's plugins/ when it isn't there, and a newer one
// replaces it when it wasn't changed since Chimera put it there, whether or not the computer
// can run it just then: the one that's there says what's missing. One the person changed is
// left as it is, a Head of their own with that name too, and one they deleted stays deleted
// (heads.json remembers). The files a person is meant to edit (song-folders.txt) are written
// once, kept across updates and left out of the comparison.

import (
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/json"
	"io/fs"
	"log"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strings"
)

//go:embed heads
var chimeraHeads embed.FS

// headSettingsFiles are a built-in Head's files for the person to edit.
var headSettingsFiles = map[string]bool{"song-folders.txt": true, "settings.txt": true}

// builtinHeadsWanted says, for each built-in Head, whether it belongs on this computer (and
// why not). A Head missing here is never installed.
var builtinHeadsWanted = map[string]func() (bool, string){
	"mixxer": mixxerHere,
}

// headsState is heads.json in the data folder.
type headsState struct {
	Builtins map[string]string `json:"builtins,omitempty"` // ID: the hash of the copy Chimera put in plugins/
	Removed  []string          `json:"removed,omitempty"`  // built-in Heads the person deleted
}

func headsStatePath(dataDir string) string { return filepath.Join(dataDir, "heads.json") }

func loadHeadsState(dataDir string) headsState {
	var st headsState
	if b, err := os.ReadFile(headsStatePath(dataDir)); err == nil {
		_ = json.Unmarshal(b, &st)
	}
	if st.Builtins == nil {
		st.Builtins = map[string]string{}
	}
	return st
}

// builtinHeadNames are the Heads built into Chimera (app/heads).
func builtinHeadNames() []string {
	entries, err := fs.ReadDir(chimeraHeads, "heads")
	if err != nil {
		return nil
	}
	var names []string
	for _, e := range entries {
		if e.IsDir() && pluginIDRe.MatchString(e.Name()) {
			names = append(names, e.Name())
		}
	}
	return names
}

// installBuiltinHeads puts Chimera's own Heads that belong on this computer into the data
// folder's plugins/ (see the top of this file). It returns the IDs it installed or updated.
func installBuiltinHeads(dataDir string) []string {
	st := loadHeadsState(dataDir)
	dir := filepath.Join(dataDir, "plugins")
	putHeadsBack(dir)
	changed := false
	var done []string
	for _, name := range builtinHeadNames() {
		wanted := builtinHeadsWanted[name]
		if wanted == nil || slices.Contains(st.Removed, name) {
			continue
		}
		dst := filepath.Join(dir, name)
		if ok, why := wanted(); !ok && !fileExists(dst) {
			log.Printf("heads: not installing the built-in %s Head: %s", name, why)
			continue
		}
		src, err := fs.Sub(chimeraHeads, "heads/"+name)
		if err != nil {
			continue
		}
		want := headHash(src)
		rec := st.Builtins[name]
		if _, err := os.Stat(dst); err == nil {
			have := headHash(os.DirFS(dst))
			if rec == "" || have != rec || have == want {
				if have == want && rec != want {
					st.Builtins[name], changed = want, true
				}
				continue // the person's own Head of that name, changed by them, or up to date
			}
		} else if rec != "" { // Chimera put it there before and it's gone: the person deleted it
			st.Removed = append(st.Removed, name)
			changed = true
			log.Printf("heads: the built-in %s Head was deleted, so it stays deleted (heads.json)", name)
			continue
		}
		if err := os.MkdirAll(dir, 0o755); err != nil {
			log.Printf("heads: %v", err)
			return done
		}
		if err := copyHeadFS(src, dir, name); err != nil {
			log.Printf("heads: couldn't install the built-in %s Head: %v", name, err)
			continue
		}
		st.Builtins[name], changed = want, true
		done = append(done, name)
		log.Printf("heads: installed the built-in %s Head in %s", name, dst)
	}
	if changed {
		if b, err := json.MarshalIndent(st, "", "  "); err == nil {
			_ = writeFileAtomic(headsStatePath(dataDir), b)
		}
	}
	return done
}

// headHash is a Head's files as one hash: every one but its settings files and, as go:embed
// leaves them out, names starting with . or _ (a __pycache__ that running it by hand left).
func headHash(fsys fs.FS) string {
	var names []string
	_ = fs.WalkDir(fsys, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if p != "." && (strings.HasPrefix(d.Name(), ".") || strings.HasPrefix(d.Name(), "_")) {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if d.Type().IsRegular() && !headSettingsFiles[p] {
			names = append(names, p)
		}
		return nil
	})
	sort.Strings(names)
	h := sha256.New()
	for _, n := range names {
		b, err := fs.ReadFile(fsys, n)
		if err != nil {
			continue
		}
		h.Write([]byte(n + "\x00"))
		sum := sha256.Sum256(b)
		h.Write(sum[:])
	}
	return hex.EncodeToString(h.Sum(nil))
}

// copyHeadFS writes a built-in Head into dir/name, replacing what's there whole (into a
// hidden folder beside it first, then moved into place), but with the settings files of the
// copy it replaces.
func copyHeadFS(src fs.FS, dir, name string) error {
	tmp, err := os.MkdirTemp(dir, "."+name+".new-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	if err := os.Chmod(tmp, 0o755); err != nil { // (a temp folder starts private)
		return err
	}
	err = fs.WalkDir(src, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		to := filepath.Join(tmp, filepath.FromSlash(p))
		if d.IsDir() {
			return os.MkdirAll(to, 0o755)
		}
		if !d.Type().IsRegular() {
			return nil
		}
		b, err := fs.ReadFile(src, p)
		if err != nil {
			return err
		}
		mode := os.FileMode(0o644)
		if path.Ext(p) == ".py" || path.Ext(p) == ".sh" {
			mode = 0o755
		}
		return os.WriteFile(to, b, mode)
	})
	if err != nil {
		return err
	}
	dst := filepath.Join(dir, name)
	for f := range headSettingsFiles { // the person's own settings stay
		if b, err := os.ReadFile(filepath.Join(dst, f)); err == nil {
			if err := os.WriteFile(filepath.Join(tmp, f), b, 0o644); err != nil {
				return err
			}
		}
	}
	return putFolder(tmp, dst)
}

// hiddenBeside is a folder beside dst that nothing takes for a Head, by its name's first letter (pluginDirs).
func hiddenBeside(dst, what string) string {
	return filepath.Join(filepath.Dir(dst), "."+filepath.Base(dst)+"."+what)
}

// putFolder puts a folder that's ready in dst's place. What's there goes aside first, and comes back if the new one can't
// go there.
func putFolder(ready, dst string) error {
	old := hiddenBeside(dst, "old")
	_ = os.RemoveAll(old)
	if _, err := os.Lstat(dst); err == nil {
		if err := stubborn(func() error { return os.Rename(dst, old) }); err != nil {
			return err
		}
	}
	if err := stubborn(func() error { return os.Rename(ready, dst) }); err != nil {
		_ = os.Rename(old, dst)
		return err
	}
	_ = os.RemoveAll(old)
	return nil
}

// putHeadsBack finishes what a Chimera that ended as it put one of its own Heads into the heads folder left there: the copy
// that went aside is back where nothing has taken its place (and brought up to date like any other), and the rest goes.
func putHeadsBack(dir string) {
	carried, _ := fs.ReadDir(builtinHeads, "builtin-heads")
	names := builtinHeadNames()
	for _, e := range carried {
		names = append(names, e.Name())
	}
	for _, name := range names {
		dst := filepath.Join(dir, name)
		if !fileExists(dst) {
			_ = os.Rename(hiddenBeside(dst, "old"), dst)
		}
		for _, left := range []string{hiddenBeside(dst, "old"), hiddenBeside(dst, "new"), dst + ".partial"} { // (the last is what versions up to 1.2.0 left)
			_ = os.RemoveAll(left)
		}
	}
}

// ---------- Mixxer ----------

// Mixxer is called chimeraMX since its version 57: its repository, so the folder (a clone, or
// GitHub's zip unpacked), and the app built in it. The new names are looked for first, then
// the old ones. The app's program inside is still called Mixxer, and so is the Head.
var (
	mixxerFolders = []string{"chimeraMX", "chimeraMX-main", "Mixxer"}
	mixxerApps    = []string{"ChimeraMX.app", "Mixxer.app"}
)

// mixxerHere says whether this computer can run Mixxer's Head: a Mac with the chimeraMX folder
// with its toolkit, and the app built from it. The Head looks in the same places (run.py).
func mixxerHere() (bool, string) {
	if runtime.GOOS != "darwin" {
		return false, "chimeraMX runs on Macs only"
	}
	home, bare := findMixxerCheckout()
	switch {
	case home == "" && bare != "":
		return false, bare + " has no toolkit (agent/toolkit/mixxer), which the Head runs"
	case home == "":
		return false, "there's no chimeraMX folder (called Mixxer before its version 57) with its toolkit (agent/toolkit/mixxer) in ~/Desktop, ~, ~/Documents, ~/Developer or $MIXXER_HOME"
	case findMixxerApp(home) == "":
		return false, "ChimeraMX.app isn't built (python3 build/build_app.py in " + home + ")"
	}
	return true, ""
}

// findMixxerCheckout is the chimeraMX folder with the toolkit, or "" and then a chimeraMX
// folder that is here without it, if there's one.
func findMixxerCheckout() (home, bare string) {
	h := realHome()
	dirs := []string{os.Getenv("MIXXER_HOME")}
	for _, name := range mixxerFolders {
		for _, in := range []string{"Desktop", "", "Documents", "Developer"} {
			dirs = append(dirs, filepath.Join(h, in, name))
		}
	}
	for _, d := range dirs {
		if !filepath.IsAbs(d) {
			continue
		}
		if fileExists(filepath.Join(d, "agent", "toolkit", "mixxer")) && fileExists(filepath.Join(d, "agent", "toolkit", "toolkit.py")) {
			return d, ""
		}
		if bare == "" && fileExists(filepath.Join(d, "build", "build_app.py")) {
			bare = d
		}
	}
	return "", bare
}

// findMixxerApp is the built app, or "": in the chimeraMX folder, /Applications or
// ~/Applications, under the new name in all three before the old one.
func findMixxerApp(home string) string {
	apps := []string{os.Getenv("MIXXER_APP")}
	for _, name := range mixxerApps {
		for _, in := range []string{home, "/Applications", filepath.Join(realHome(), "Applications")} {
			apps = append(apps, filepath.Join(in, name))
		}
	}
	for _, a := range apps {
		if strings.TrimSpace(a) != "" && filepath.IsAbs(a) && fileExists(filepath.Join(a, "Contents", "MacOS", "Mixxer")) {
			return a
		}
	}
	return ""
}
