package main

import (
	"context"
	"encoding/json"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// newC3DInstall is newInstallRig with a stand-in Chimera3D on the stand-in GitHub: its Studio is standInStudio
// (edit3d_test.go), which the stand-in uv's Python runs.
func newC3DInstall(t *testing.T) *installRig {
	t.Helper()
	r := newInstallRig(t)
	t.Setenv("CHIMERA3D_HOME", "")
	t.Setenv("CHIMERA3D_DATA", "")
	t.Setenv("STANDIN_LOG", filepath.Join(t.TempDir(), "studio.log"))
	t.Setenv("STANDIN_RIG", "1") // it answers GET /api/state
	t.Setenv("PYTHONDONTWRITEBYTECODE", "")
	t.Cleanup(r.app.edit3d.Stop)
	r.serveC3D(t, map[string]string{"chimera3d/studio/__main__.py": standInStudio})
	return r
}

// What's missing and whether it works are looked at one after the other: an install that ends between the two doesn't
// make a row that's ready and has something to update.
func TestARowDrawnAsItsInstallEnds(t *testing.T) {
	r := newC3DInstall(t)
	if v := r.installed(t, "chimera3d"); v.State != "ready" {
		t.Fatalf("%+v", v)
	}
	s, _ := assetToolSpecOf("chimera3d")
	dir, now := r.c3d(), s.Now
	must(t, os.Rename(dir, dir+"-away"))
	r.app.edit3d.forget()
	s.Now = func(a *App) (bool, string) { // what an install does as it ends
		must(t, os.Rename(dir+"-away", dir))
		a.edit3d.forget()
		return now(a)
	}
	if v := r.app.assetTools.view(s, r.app.assetToolPaths(), 500e9); v.State != "ready" || v.Needs != "" || v.NeedGB != 0 {
		t.Errorf("%+v", v)
	}
}

// serveC3D puts a Chimera3D of these files on the stand-in GitHub, as the one this Chimera installs.
func (r *installRig) serveC3D(t *testing.T, files map[string]string) {
	t.Helper()
	all := map[string]string{"chimera3d/__init__.py": "__version__ = \"0.1.0\"\n", "chimera3d/__main__.py": "", "chimera3d/studio/__init__.py": "", "LICENSE": "GNU GENERAL PUBLIC LICENSE\n", "install.sh": "#!/bin/sh\n"}
	for n, body := range files {
		all[n] = body
	}
	dir := t.TempDir()
	for n, body := range all {
		p := filepath.Join(dir, filepath.FromSlash(n))
		must(t, os.MkdirAll(filepath.Dir(p), 0o755))
		must(t, os.WriteFile(p, []byte(body), 0o644))
	}
	old := c3dTree
	t.Cleanup(func() { c3dTree = old })
	c3dTree = treeSum(dir, nil)
	r.host.mu.Lock()
	r.host.paths["/"+c3dRepo+"/tar.gz/"+c3dCommit] = tarGz(t, "chimera3D-"+c3dCommit, all, map[string]string{"link-out": "/etc/hosts"})
	r.host.mu.Unlock()
}

func (r *installRig) c3d() string { return filepath.Join(r.home, "chimera-tools", "Chimera3D") }

// ownC3D makes a Chimera3D of the person's own in dir, with or without the Python of its own.
func ownC3D(t *testing.T, dir string, python bool) {
	t.Helper()
	files := []string{"chimera3d/studio/__main__.py", "chimera3d/my_own_change.py"}
	if python {
		files = append(files, ".venv/bin/python")
	}
	for _, f := range files {
		p := filepath.Join(dir, filepath.FromSlash(f))
		must(t, os.MkdirAll(filepath.Dir(p), 0o755))
		must(t, os.WriteFile(p, []byte("# mine\n"), 0o755))
	}
}

// listing is every file under dir with its bytes, to see that nothing was touched.
func listing(t *testing.T, dir string) string {
	t.Helper()
	var b strings.Builder
	must(t, filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(dir, p)
		b.WriteString(rel + " " + d.Type().String())
		if d.Type().IsRegular() {
			body, _ := os.ReadFile(p)
			b.WriteString(" " + sha256Hex(body))
		}
		b.WriteString("\n")
		return nil
	}))
	return b.String()
}

// One click puts Chimera3D where Edit looks first, with a Python and packages of its own, each package held to its hash,
// and starts it once to see that it works. Edit and the models' own tool have it at once, and what it keeps goes with
// Chimera's own files.
func TestChimera3DInstallsWithOneClick(t *testing.T) {
	r := newC3DInstall(t)
	r.app.apps.Start()
	before := r.view("chimera3d")
	if before.State != "missing" || before.Needs != "its code and a small Python of its own" || before.NeedGB != 0.2 || before.SizeGB != 0.2 || before.Note != "" || before.Where != "this Mac" {
		t.Fatalf("before: %+v", before)
	}
	if v := r.app.edit3d.View(); v.OK { // and that answer would be kept half a minute
		t.Fatalf("Edit before: %+v", v)
	}
	if v := r.installed(t, "chimera3d"); v.State != "ready" || v.Note != "" || v.Needs != "" {
		t.Fatalf("after: %+v", v)
	}
	if v := r.app.edit3d.View(); !v.OK || v.Where != "~/chimera-tools/Chimera3D" {
		t.Errorf("Edit isn't there at once: %+v", v)
	}
	dir := r.c3d()
	logged, _ := os.ReadFile(r.log)
	next := filepath.Join(r.home, "chimera-tools", ".chimera3d-new", ".venv")
	for _, want := range []string{
		"venv --managed-python --python 3.12.15 --relocatable " + next,
		"pip install --python " + filepath.Join(next, "bin", "python") + " --require-hashes --only-binary :all: --no-deps --compile-bytecode -r " + filepath.Join(next, "chimera-packages.txt"),
	} {
		if !strings.Contains(string(logged), want) {
			t.Errorf("uv wasn't asked %q:\n%s", want, logged)
		}
	}
	if b, _ := os.ReadFile(filepath.Join(dir, ".venv", "chimera-packages.txt")); string(b) != c3dPackages {
		t.Error("the list of packages isn't the pinned one")
	}
	var set map[string]string
	b, _ := os.ReadFile(filepath.Join(dir, "chimera3d.json"))
	if json.Unmarshal(b, &set) != nil || set["data_dir"] != filepath.Join(r.app.dataDir, "chimera3d") {
		t.Errorf("its settings: %s", b)
	}
	if fileExists(filepath.Join(dir, "link-out")) {
		t.Error("a link in the archive came out of it")
	}
	entries, _ := os.ReadDir(filepath.Dir(dir))
	if len(entries) != 1 {
		t.Errorf("beside it is %v", entries)
	}
	// It was started once with a small model, asked, and stopped.
	log := readStandInLog(t, os.Getenv("STANDIN_LOG"))
	if len(log) != 2 || len(log[0].Start) == 0 || filepath.Base(log[0].Start[0]) != "check.stl" || !log[1].Stop {
		t.Errorf("the Studio was started like this: %+v", log)
	}
	// The models' tool.
	for end := time.Now().Add(5 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		if h, off, ok := r.app.apps.get("chimera3d"); ok && !off && h.path == dir && len(h.works) == 3 {
			break
		}
		if time.Now().After(end) {
			t.Fatal("the models' Chimera3D tool didn't find it")
		}
	}
	// A model opens in it.
	folder := t.TempDir()
	must(t, os.WriteFile(filepath.Join(folder, "crate.glb"), testCard(t, "crate", 1), 0o644))
	sess := r.app.sessions.New()
	sess.Folder = folder
	must(t, r.app.sessions.Save(sess))
	if _, err := r.app.edit3d.Open(t.Context(), edit3dOpenReq{Chat: sess.ID, Path: "crate.glb"}, windowOrigins("127.0.0.1:7470")); err != nil {
		t.Errorf("Edit: %v", err)
	}
	// Again: nothing is fetched, and nothing changes.
	was, gets := listing(t, dir), r.host.gets.Load()
	if v := r.installed(t, "chimera3d"); v.State != "ready" || r.host.gets.Load() != gets || listing(t, dir) != was {
		t.Errorf("a second install did something: %+v", v)
	}
}

// A Chimera3D of the person's own is used when it works, and never touched, whatever state it's in.
func TestAChimera3DOfThePersonsOwnIsLeftAlone(t *testing.T) {
	for _, c := range []struct {
		name          string
		make          func(t *testing.T, r *installRig) string // the folder that's theirs
		ready         bool
		note, refused string
	}{
		{"where Chimera's goes", func(t *testing.T, r *installRig) string { ownC3D(t, r.c3d(), true); return r.c3d() }, true,
			"Chimera uses your own, in ~/chimera-tools/Chimera3D.", ""},
		{"somewhere else", func(t *testing.T, r *installRig) string {
			d := filepath.Join(r.home, "Developer", "Chimera3D")
			ownC3D(t, d, true)
			return d
		}, true, "Chimera uses your own, in ~/Developer/Chimera3D.", ""},
		{"without its Python", func(t *testing.T, r *installRig) string { ownC3D(t, r.c3d(), false); return r.c3d() }, false,
			"Chimera3D is in ~/chimera-tools/Chimera3D, but without the Python of its own it runs on: run its install.sh there first.", "run its install.sh there first"},
		{"something else by that name", func(t *testing.T, r *installRig) string {
			must(t, os.MkdirAll(r.c3d(), 0o755))
			must(t, os.WriteFile(filepath.Join(r.c3d(), "my models.txt"), []byte("mine"), 0o644))
			return r.c3d()
		}, false, "There's a folder of your own at ~/chimera-tools/Chimera3D, where Chimera3D goes. Move it somewhere else, then install this.", "a folder of your own at ~/chimera-tools/Chimera3D"},
		{"a link to a folder", func(t *testing.T, r *installRig) string {
			d := filepath.Join(r.home, "elsewhere")
			ownC3D(t, d, false)
			must(t, os.WriteFile(c3dMark(d), []byte("whatever it says"), 0o644))
			must(t, os.MkdirAll(filepath.Dir(r.c3d()), 0o755))
			must(t, os.Symlink(d, r.c3d()))
			return d
		}, false, "Chimera3D is in ~/chimera-tools/Chimera3D, but without the Python of its own it runs on: run its install.sh there first.", "run its install.sh there first"},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := newC3DInstall(t)
			theirs := c.make(t, r)
			was := listing(t, theirs)
			v := r.view("chimera3d")
			if want := map[bool]string{true: "ready", false: "missing"}[c.ready]; v.State != want || v.Note != c.note || v.Needs != "" {
				t.Errorf("its row: %+v", v)
			}
			v = r.installed(t, "chimera3d")
			if c.ready && v.State != "ready" || !c.ready && (v.State != "failed" || !strings.Contains(v.Note, c.refused)) {
				t.Errorf("after pressing its button: %+v", v)
			}
			if listing(t, theirs) != was {
				t.Errorf("their folder changed:\n%s\nfrom\n%s", listing(t, theirs), was)
			}
			if r.host.gets.Load() != 0 {
				t.Error("something was downloaded")
			}
		})
	}

	// One that can't run, somewhere else: Chimera's goes in its own place, and theirs stays.
	r := newC3DInstall(t)
	theirs := filepath.Join(r.home, "Desktop", "Chimera3D")
	ownC3D(t, theirs, false)
	was := listing(t, theirs)
	if v := r.view("chimera3d"); v.State != "missing" || v.Needs == "" || v.Note != "" {
		t.Errorf("with theirs unable to run elsewhere: %+v", v)
	}
	if v := r.installed(t, "chimera3d"); v.State != "ready" || v.Note != "" || r.app.edit3d.View().Where != "~/chimera-tools/Chimera3D" || listing(t, theirs) != was {
		t.Errorf("after: %+v, Edit in %s", v, r.app.edit3d.View().Where)
	}
}

// Its row waits its turn, stops and goes on, and says why it can't go on; none of that leaves half a Chimera3D.
func TestChimera3DsRowWhenItsInstallDoesntGoThrough(t *testing.T) {
	r := newC3DInstall(t)
	nothing := func(when string) {
		t.Helper()
		if entries, _ := os.ReadDir(filepath.Dir(r.c3d())); len(entries) != 0 {
			t.Errorf("%s left %v", when, entries)
		}
		if r.app.edit3d.forget(); r.app.edit3d.View().OK {
			t.Errorf("%s: Edit counts on it", when)
		}
	}

	// No room for it.
	room := freeSpace
	t.Cleanup(func() { freeSpace = room })
	freeSpace = func(string) int64 { return 2_100_000_000 }
	if err := r.app.assetTools.Install("chimera3d"); err == nil || err.Error() != "Chimera3D Studio needs about 2.2 GB free on this Mac, and it has 2.1 GB. Make some room and try again." {
		t.Errorf("with no room: %v", err)
	}
	freeSpace = room

	// Waiting for another install, then stopped halfway through its own download.
	r.host.mu.Lock()
	r.host.slow = make(chan struct{})
	r.host.mu.Unlock()
	must(t, r.app.assetTools.Install("rembg"))
	must(t, r.app.assetTools.Install("chimera3d"))
	if v := r.view("chimera3d"); v.State != "waiting" || v.Job.After != "Background remover" {
		t.Errorf("waiting: %+v", v)
	}
	r.app.assetTools.Stop("rembg")
	for end := time.Now().Add(10 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		if v := r.view("chimera3d"); v.State == "running" && v.Job.Phase == "Downloading Chimera3D (4 MB)" {
			break
		} else if time.Now().After(end) {
			t.Fatalf("it never got to its download: %+v", v)
		}
	}
	r.app.assetTools.Stop("chimera3d")
	if v := r.waitFor(t, "chimera3d", "stopped"); v.Needs == "" {
		t.Errorf("stopped: %+v", v)
	}
	nothing("a stop")
	r.host.mu.Lock()
	close(r.host.slow)
	r.host.slow = nil
	r.host.mu.Unlock()

	// Not the version it should be.
	right := c3dTree
	c3dTree = "another"
	if v := r.installed(t, "chimera3d"); v.State != "failed" || !strings.Contains(v.Note, "what came isn't the version it should be, so it was thrown away") {
		t.Errorf("another version: %+v", v)
	}
	nothing("another version")
	c3dTree = right

	// No internet: that's said in words.
	was := codeloadBase
	codeloadBase = "http://127.0.0.1:1"
	if v := r.installed(t, "chimera3d"); v.State != "failed" || v.Note != "127.0.0.1 can't be reached from this computer now. Try again once it's on the internet: it goes on from what it has." {
		t.Errorf("no internet: %+v", v)
	}
	nothing("no internet")
	codeloadBase = was

	// A package that doesn't install.
	t.Setenv("FAKE_PIP_FAILS", "1")
	if v := r.installed(t, "chimera3d"); v.State != "failed" || !strings.Contains(v.Note, "its Python packages didn't install") {
		t.Errorf("no packages: %+v", v)
	}
	nothing("a failed package")
	t.Setenv("FAKE_PIP_FAILS", "")

	// It's there, but its Studio doesn't start.
	r.serveC3D(t, map[string]string{"chimera3d/studio/__main__.py": "raise SystemExit('this computer is too old for it')\n"})
	if v := r.installed(t, "chimera3d"); v.State != "failed" || !strings.Contains(v.Note, "Chimera3D is downloaded, but it doesn't work here: Chimera3D Studio didn't start: this computer is too old for it") {
		t.Errorf("a Studio that doesn't start: %+v", v)
	}
	nothing("a Studio that doesn't start")

	// And then it goes through, past what a Chimera that ended in the middle left.
	r.serveC3D(t, map[string]string{"chimera3d/studio/__main__.py": standInStudio})
	must(t, os.MkdirAll(filepath.Join(filepath.Dir(r.c3d()), ".chimera3d-new", "half"), 0o755))
	if v := r.installed(t, "chimera3d"); v.State != "ready" || fileExists(filepath.Join(r.c3d(), "half")) {
		t.Errorf("at last: %+v", v)
	}
}

// Where there's none of a tool that needs no graphics card, its row says so in words of its own.
func TestToolsThatNeedNoGraphicsCardSpeakForThemselves(t *testing.T) {
	old := assetPlatform
	t.Cleanup(func() { assetPlatform = old })
	a := NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:1")
	said := map[string]string{}
	for _, assetPlatform = range []string{"linux/arm64", "windows/arm64", "darwin/amd64", "freebsd/amd64"} {
		n := 0
		for _, s := range toolSpecs() {
			if !s.Anywhere {
				continue
			}
			n++
			why := a.assetToolWhyNot(s)
			if v := a.assetTools.view(s, a.assetToolPaths(), 0); why == "" || v.State != "unsupported" || v.Note != why {
				t.Errorf("%s on %s: %q, %+v", s.ID, assetPlatform, why, v)
			}
			if other := said[why]; other != "" && other != s.ID {
				t.Errorf("%s says the words of %s: %s", s.ID, other, why)
			}
			said[why] = s.ID
		}
		if n < 2 {
			t.Errorf("only %d such tools on %s", n, assetPlatform)
		}
	}
	for _, assetPlatform = range []string{"darwin/arm64", "linux/amd64", "windows/amd64"} {
		if why := a.assetToolWhyNot(chimera3dSpec); why != "" {
			t.Errorf("Chimera3D on %s: %s", assetPlatform, why)
		}
	}
	// One that forgot to say isn't given another's.
	if why := a.assetToolWhyNot(assetToolSpec{ID: "new", Anywhere: true}); why != "" {
		t.Errorf("a tool that says nothing says %q", why)
	}
}

// A later Chimera has a newer Chimera3D: the older one goes on working until Update, which waits for a model that's open
// in Edit, keeps its settings, and leaves the older one where it was when the newer one doesn't work.
func TestAnOlderChimera3DIsBroughtUpToDate(t *testing.T) {
	r := newC3DInstall(t)
	if v := r.installed(t, "chimera3d"); v.State != "ready" {
		t.Fatalf("%+v", v)
	}
	dir := r.c3d()
	must(t, os.WriteFile(filepath.Join(dir, "chimera3d.json"), []byte(`{"data_dir": "/Volumes/Models"}`), 0o644))
	was := listing(t, dir)

	// The newer one doesn't start: the older one stays, and works.
	r.serveC3D(t, map[string]string{"chimera3d/studio/__main__.py": "raise SystemExit('no')\n", "chimera3d/newer.py": ""})
	v := r.view("chimera3d")
	if v.State != "ready" || v.Needs != "its newer version" || v.Note != "This Chimera has a newer one. Yours works as it is until then." || v.NeedGB == 0 || !r.app.edit3d.View().OK {
		t.Errorf("an older one: %+v", v)
	}
	if v := r.installed(t, "chimera3d"); v.State != "failed" || !strings.Contains(v.Note, "it doesn't work here") {
		t.Errorf("a newer one that doesn't start: %+v", v)
	}
	if listing(t, dir) != was || !r.app.edit3d.View().OK {
		t.Error("the older one didn't stay as it was")
	}

	// One that starts, while a model is open. The Finder has shown its folders meanwhile.
	must(t, os.WriteFile(filepath.Join(dir, "chimera3d", ".DS_Store"), []byte("Finder"), 0o644))
	must(t, os.WriteFile(filepath.Join(dir, ".DS_Store"), []byte("Finder"), 0o644))
	r.serveC3D(t, map[string]string{"chimera3d/studio/__main__.py": standInStudio, "chimera3d/newer.py": ""})
	folder := t.TempDir()
	must(t, os.WriteFile(filepath.Join(folder, "crate.glb"), testCard(t, "crate", 1), 0o644))
	sess := r.app.sessions.New()
	sess.Folder = folder
	must(t, r.app.sessions.Save(sess))
	open, err := r.app.edit3d.Open(t.Context(), edit3dOpenReq{Chat: sess.ID, Path: "crate.glb"}, windowOrigins("127.0.0.1:7470"))
	must(t, err)
	must(t, r.app.assetTools.Install("chimera3d"))
	for end := time.Now().Add(20 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		v := r.view("chimera3d")
		if v.State == "running" && v.Job.Phase == "Waiting until the 3D model that's open in Edit is closed" {
			break
		}
		if v.State != "running" || time.Now().After(end) {
			t.Fatalf("with a model open: %+v", v)
		}
	}
	if fileExists(filepath.Join(dir, "chimera3d", "newer.py")) {
		t.Error("it was changed under the model that's open")
	}
	// Another is opened as the first is closed, which takes its Studio a moment: that one is waited for as well.
	slow := os.Getenv("STANDIN_LOG") + ".slow"
	must(t, os.WriteFile(slow, nil, 0o644))
	type opened struct {
		edit3dReply
		err error
	}
	next, asked := make(chan opened, 1), len(readStandInLog(t, os.Getenv("STANDIN_LOG")))
	go func() {
		o, err := r.app.edit3d.Open(t.Context(), edit3dOpenReq{Chat: sess.ID, Path: "crate.glb", Force: true}, windowOrigins("127.0.0.1:7470"))
		next <- opened{o, err}
	}()
	for end := time.Now().Add(20 * time.Second); len(readStandInLog(t, os.Getenv("STANDIN_LOG"))) == asked; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("the Studio was never asked to open it")
		}
	}
	if n := r.app.edit3d.View().Open; n != 2 {
		t.Errorf("one open and one that's being opened count as %d", n)
	}
	r.app.edit3d.Close(open.ID)
	second := <-next
	if second.err != nil || fileExists(filepath.Join(dir, "chimera3d", "newer.py")) {
		t.Fatalf("a model opened just then: %v", second.err)
	}
	must(t, os.Remove(slow))
	r.app.edit3d.Close(second.ID)
	if v := r.waitFor(t, "chimera3d", "ready", "failed"); v.State != "ready" || v.Needs != "" || v.Note != "" {
		t.Errorf("brought up to date: %+v", v)
	}
	set, _ := os.ReadFile(filepath.Join(dir, "chimera3d.json"))
	if !fileExists(filepath.Join(dir, "chimera3d", "newer.py")) || string(set) != `{"data_dir": "/Volumes/Models"}` {
		t.Errorf("what's there isn't the newer one with the settings of the older: %s", set)
	}
	if entries, _ := os.ReadDir(filepath.Dir(dir)); len(entries) != 1 {
		t.Errorf("beside it is %v", entries)
	}

	// Someone who changed the code of it made it theirs.
	must(t, os.WriteFile(filepath.Join(dir, "chimera3d", "__init__.py"), []byte("# mine now\n"), 0o644))
	was = listing(t, dir)
	r.serveC3D(t, map[string]string{"chimera3d/studio/__main__.py": standInStudio, "chimera3d/newest.py": ""})
	if v := r.installed(t, "chimera3d"); v.State != "failed" || !strings.Contains(v.Note, "was changed since Chimera put it there, so it was left as it is") || listing(t, dir) != was {
		t.Errorf("one the person changed: %+v", v)
	}
}

// Its packages are the ones its Studio needs, each with a hash for a Mac, Linux and Windows, and nothing else.
func TestChimera3DsPackagesArePinned(t *testing.T) {
	var names []string
	for _, l := range strings.Split(strings.TrimSpace(c3dPackages), "\n") {
		name, rest, _ := strings.Cut(l, "==")
		names = append(names, name)
		if strings.Count(rest, "--hash=sha256:") < 3 {
			t.Errorf("%s isn't held to a hash for each computer: %s", name, l)
		}
	}
	if strings.Join(names, " ") != "brotli fonttools numpy pillow" {
		t.Errorf("the packages: %v", names)
	}
	if len(c3dTree) != 64 || len(c3dCommit) != 40 || strings.Count(c3dPython, ".") != 2 {
		t.Error("its code or its Python isn't pinned")
	}
}

// While an Update of Chimera3D waits for the model that's open in Edit, a model of the network's can go on using it: that
// wait may take hours. The update goes in once Edit is closed.
func TestAnUpdateOfChimera3DWaitsWithoutItsTurn(t *testing.T) {
	r := newC3DInstall(t)
	if v := r.installed(t, "chimera3d"); v.State != "ready" {
		t.Fatalf("%+v", v)
	}
	r.serveC3D(t, map[string]string{"chimera3d/studio/__main__.py": standInStudio, "chimera3d/newer.py": ""})
	folder := t.TempDir()
	must(t, os.WriteFile(filepath.Join(folder, "crate.glb"), testCard(t, "crate", 1), 0o644))
	sess := r.app.sessions.New()
	sess.Folder = folder
	must(t, r.app.sessions.Save(sess))
	open, err := r.app.edit3d.Open(t.Context(), edit3dOpenReq{Chat: sess.ID, Path: "crate.glb"}, windowOrigins("127.0.0.1:7470"))
	must(t, err)
	must(t, r.app.assetTools.Install("chimera3d"))
	waitFor(t, "the update to wait", func() bool {
		v := r.view("chimera3d")
		return v.Job != nil && v.Job.Phase == "Waiting until the 3D model that's open in Edit is closed"
	})
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	leave, ok := r.app.apps.turn(ctx.Done(), "chimera3d", func() {})
	if !ok {
		t.Fatal("a model's call waits for Edit too")
	}
	// Nor does it go in while that call runs.
	r.app.edit3d.Close(open.ID)
	time.Sleep(1200 * time.Millisecond)
	if v := r.view("chimera3d"); v.State != "running" || v.Job.Phase != "Waiting for a model that's using Chimera3D now" {
		t.Errorf("while a model uses it: %+v", v)
	}
	leave()
	if v := r.waitFor(t, "chimera3d", "ready", "failed"); v.State != "ready" || !fileExists(filepath.Join(r.c3d(), "chimera3d", "newer.py")) {
		t.Errorf("%+v", v)
	}
}

// An edit ends with its window, also with one that says nothing as it goes: closed as the model was still opening, or its
// page crashed. It would keep the Studio up, and every update waiting. One that's shown again meanwhile stays open.
func TestAnEditEndsWithItsWindow(t *testing.T) {
	was := edit3dGone
	edit3dGone = 300 * time.Millisecond
	t.Cleanup(func() { edit3dGone = was })
	r := newC3DInstall(t)
	if v := r.installed(t, "chimera3d"); v.State != "ready" {
		t.Fatalf("%+v", v)
	}
	folder := t.TempDir()
	must(t, os.WriteFile(filepath.Join(folder, "hero.glb"), riggedGLB(65, 20), 0o644))
	sess := r.app.sessions.New()
	sess.Folder = folder
	must(t, r.app.sessions.Save(sess))
	e, what := r.app.edit3d, edit3dOpenReq{Chat: sess.ID, Path: "hero.glb"}
	ctx, cancel := context.WithCancel(t.Context())
	go func() { // the window goes as the Studio has just come up
		for done := false; !done; time.Sleep(100 * time.Microsecond) {
			e.mu.Lock()
			done = e.url != ""
			e.mu.Unlock()
		}
		cancel()
	}()
	if o, err := e.Open(ctx, what, windowOrigins("127.0.0.1:7470")); err == nil || e.View().Open != 0 {
		t.Errorf("with its window gone: %+v, %v, %d open", o, err, e.View().Open)
	}
	e.mu.Lock()
	idle := e.idle != nil
	e.mu.Unlock()
	if !idle {
		t.Error("the Studio stays up for nobody")
	}

	srv := serveFor(t, r.app.routes())
	o, err := e.Open(t.Context(), what, windowOrigins("127.0.0.1:7470"))
	must(t, err)
	line := func() context.CancelFunc {
		ctx, cancel := context.WithCancel(t.Context())
		q, _ := http.NewRequestWithContext(ctx, "GET", srv.URL+"/api/edit3d/"+o.ID+"/line", nil)
		res, err := http.DefaultClient.Do(q)
		if err != nil || res.StatusCode != 200 {
			t.Fatalf("its line: %v %v", res, err)
		}
		t.Cleanup(func() { cancel(); res.Body.Close() })
		return cancel
	}
	first := line()
	first()
	time.Sleep(100 * time.Millisecond)
	second := line()
	time.Sleep(600 * time.Millisecond)
	if e.View().Open != 1 {
		t.Error("an edit that's shown again was closed")
	}
	second()
	waitFor(t, "the edit of a window that's gone to be closed", func() bool { return e.View().Open == 0 })
	if res, err := http.Get(srv.URL + "/api/edit3d/" + o.ID + "/line"); err != nil || res.StatusCode != 404 {
		t.Errorf("a closed one's line: %v %v", res, err)
	} else {
		res.Body.Close()
	}
}
