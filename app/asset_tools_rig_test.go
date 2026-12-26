package main

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// ---------- rigged characters and Blender (Dec 3) ----------

// fakeBlender is a stand-in Blender program: it says its version, as Blender does.
func fakeBlender(version string) string {
	return "#!/bin/sh\necho 'Blender " + version + "'\necho '\tbuild date: 2026-11-24'\n"
}

func majorMinor(version string) string {
	parts := strings.Split(version, ".")
	return parts[0] + "." + parts[1]
}

// fakeBlenderApp makes a stand-in Blender.app in dir: its program, its Info.plist and the
// folder of its own files named by its version, as blender.org's has them.
func fakeBlenderApp(t *testing.T, dir, name, version string) string {
	t.Helper()
	app := filepath.Join(dir, name)
	for _, d := range []string{"Contents/MacOS", "Contents/Resources/" + majorMinor(version) + "/scripts"} {
		if err := os.MkdirAll(filepath.Join(app, filepath.FromSlash(d)), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	plist := "<?xml version=\"1.0\"?>\n<plist version=\"1.0\"><dict>\n<key>CFBundleShortVersionString</key>\n<string>" + version + "</string>\n</dict></plist>\n"
	os.WriteFile(filepath.Join(app, "Contents", "Info.plist"), []byte(plist), 0o644)
	if err := os.WriteFile(filepath.Join(app, "Contents", "MacOS", "Blender"), []byte(fakeBlender(version)), 0o755); err != nil {
		t.Fatal(err)
	}
	return app
}

// isolateBlender keeps the Blenders this computer really has out of a test.
func isolateBlender(t *testing.T) {
	old := systemApplications
	systemApplications = t.TempDir()
	t.Cleanup(func() { systemApplications = old })
	t.Setenv("PATH", "/usr/bin:/bin:/usr/sbin:/sbin")
}

// serveBlender puts a stand-in build of Blender for platform on the stand-in host, in place of
// blender.org's, for this test.
func serveBlender(t *testing.T, h *fakeHost, platform string, body []byte) blenderBuild {
	t.Helper()
	old, oldBase := blenderBuilds[platform], blenderBase
	t.Cleanup(func() { blenderBuilds[platform], blenderBase = old, oldBase })
	b := old
	b.Size, b.SHA256, b.Unpacked = int64(len(body)), sha256Hex(body), 1_000_000
	blenderBuilds[platform] = b
	blenderBase = h.srv.URL + "/release/Blender5.2"
	h.mu.Lock()
	h.paths["/release/Blender5.2/"+b.Name] = body
	h.mu.Unlock()
	return b
}

// TestTheRigHeadComesWithItsTemplate: Chimera carries the rig Head with its open template, and
// installs it with this computer's 3D Head's scripts in its shape3d/ (a Mac's, or a PC's); a rig
// Head that's someone's own (FX4's, built on ComfyUI) is left as it is, and its row asks for
// nothing it doesn't use.
func TestTheRigHeadComesWithItsTemplate(t *testing.T) {
	files, err := builtinHeadFiles("rig-transfer")
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"plugin.json", "run.py", "rig.py", "cutout.py", "viewer.py", "templates/open-male/template.blend",
		"templates/open-male/template.json", "templates/open-male/template.png", "templates/open-male/template-alpha.png", "templates/open-male/LICENSE.txt"} {
		if len(files[f]) == 0 {
			t.Errorf("the rig Head lacks %s", f)
		}
	}
	for f := range files {
		if strings.HasPrefix(f, "templates/") && !strings.HasPrefix(f, "templates/open-male/") {
			t.Errorf("a template other than the open one is carried: %s", f)
		}
	}
	if !bytes.Contains(files["templates/open-male/LICENSE.txt"], []byte("CC0 1.0")) {
		t.Error("the template's licence doesn't say CC0")
	}
	var tpl struct {
		Clips map[string]json.RawMessage `json:"clips"`
	}
	if json.Unmarshal(files["templates/open-male/template.json"], &tpl) != nil || len(tpl.Clips) != 20 || tpl.Clips["PistolShoot"] == nil || tpl.Clips["SwordAttack"] == nil {
		t.Errorf("the template's clips: %d", len(tpl.Clips))
	}
	var m struct {
		Version string `json:"version"`
		Pose    string `json:"pose_picture"`
		GPU     bool   `json:"gpu"`
	}
	if json.Unmarshal(files["plugin.json"], &m) != nil || m.Version != "0.3.0" || !m.GPU || len(files[m.Pose]) == 0 {
		t.Errorf("plugin.json: %+v", m)
	}
	mac, _ := builtinHeads.ReadFile("builtin-heads/hunyuan3d-mac/run.py")
	macJob, _ := builtinHeads.ReadFile("builtin-heads/hunyuan3d-mac/job.py")
	if !bytes.Equal(files["shape3d/run.py"], mac) || !bytes.Equal(files["shape3d/job.py"], macJob) {
		t.Error("on a Mac its shape3d/ isn't the Mac's 3D Head")
	}
	macSum := embeddedHeadSum("rig-transfer")

	old := assetPlatform
	assetPlatform = "linux/amd64"
	pcFiles, _ := builtinHeadFiles("rig-transfer")
	pcSum := embeddedHeadSum("rig-transfer")
	assetPlatform = old
	pc, _ := builtinHeads.ReadFile("builtin-heads/hunyuan3d-win/run.py")
	if !bytes.Equal(pcFiles["shape3d/run.py"], pc) || pcSum == macSum {
		t.Error("on a PC its shape3d/ isn't the PC's 3D Head")
	}

	// installed as it's carried, and recorded
	a := &App{dataDir: t.TempDir(), subs: map[chan struct{}]struct{}{}}
	dir, err := a.installBuiltinHead("rig-transfer")
	if err != nil {
		t.Fatal(err)
	}
	if dirHeadSum(dir) != macSum || a.builtinHeadsRecord()["rig-transfer"] != macSum || a.ownHead("rig-transfer") {
		t.Error("not installed as Chimera carries it")
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "shape3d", "job.py")); !bytes.Equal(b, macJob) {
		t.Error("its shape3d/job.py isn't the 3D Head's")
	}

	// someone's own rig Head is theirs
	a2 := &App{dataDir: t.TempDir(), subs: map[chan struct{}]struct{}{}}
	own := filepath.Join(a2.dataDir, "plugins", "rig-transfer")
	os.MkdirAll(own, 0o755)
	os.WriteFile(filepath.Join(own, "plugin.json"), []byte(`{"id": "rig-transfer", "version": "0.1.1-linux1"}`), 0o644)
	if !a2.ownHead("rig-transfer") {
		t.Fatal("someone's own rig Head isn't counted as theirs")
	}
	if _, err := a2.installBuiltinHead("rig-transfer"); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(own, "plugin.json")); !strings.Contains(string(b), "0.1.1-linux1") || fileExists(filepath.Join(own, "rig.py")) {
		t.Error("someone's own rig Head was replaced")
	}
	at := NewAssetTools(a2)
	if n := at.needs(rigSpec, a2.assetToolPaths()); len(n.parts) != 0 {
		t.Errorf("an own rig Head's row asks for %v", n.parts)
	}
	// a cached sum follows a change
	before := cachedHeadSum(own)
	os.WriteFile(filepath.Join(own, "run.py"), []byte("# theirs\n"), 0o644)
	if cachedHeadSum(own) == before || cachedHeadSum(own) != dirHeadSum(own) {
		t.Error("the cached sum didn't follow a new file")
	}
}

// On a PC Python writes a text file in the PC's own code page, which lacks most letters: a folder of that name in what
// Blender says mustn't cost the character it has just rigged. (The code page here has none but ASCII's.)
func TestTheRigHeadsLogTakesAnyLetters(t *testing.T) {
	py := findPython()
	if py == "" || runtime.GOOS == "windows" {
		t.Skip("runs a stand-in Blender with this computer's Python")
	}
	dir := t.TempDir()
	blender := filepath.Join(dir, "blender")
	os.WriteFile(blender, []byte("#!/bin/sh\nprintf 'PROGRESS 0.500 Rigging\\nSaved Łukasz 日本/\\377.glb\\n'\n"), 0o755)
	cmd := exec.Command(py, "-B", "-c", "import sys\nsys.path.insert(0, sys.argv[1])\nimport run\nrun.run_blender('job.json', sys.argv[2], (0, 1))", filepath.Join("builtin-heads", "rig-transfer"), dir)
	cmd.Env = []string{"PATH=/usr/bin:/bin", "HOME=" + dir, "CHIMERA_BLENDER=" + blender, "LC_ALL=C", "PYTHONUTF8=0", "PYTHONCOERCECLOCALE=0"}
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "last-rig.log")); string(b) != "Saved Łukasz 日本/\ufffd.glb" {
		t.Errorf("its log is %q", b)
	}

	// Nor what the program that cuts the character out says beside its answer.
	cutter := filepath.Join(dir, "python")
	os.WriteFile(cutter, []byte("#!/bin/sh\necho 'No model in C:\\Łukasz' >&2\necho '{\"error\": \"nothing is left\"}'\n"), 0o755)
	cmd = exec.Command(py, "-B", "-c", `
import os, sys, types
sys.path.insert(0, sys.argv[1])
import run
run.shape3d = lambda: (types.SimpleNamespace(job_env=lambda cache: dict(os.environ, NUMBA_CACHE_DIR=cache)), "")
run.shape_python = lambda module: sys.argv[2]
run.probe = lambda: {"have": True}
print(run.run({"image": {"name": "x.png", "data_base64": "eA=="}}, sys.argv[3])[0]["error"])
`, filepath.Join("builtin-heads", "rig-transfer"), cutter, dir)
	cmd.Env = []string{"PATH=/usr/bin:/bin", "HOME=" + dir, "LC_ALL=C", "PYTHONUTF8=0", "PYTHONCOERCECLOCALE=0"}
	if out, err := cmd.CombinedOutput(); err != nil || !strings.HasSuffix(string(out), "\nCouldn't use that picture: nothing is left.\n") {
		t.Errorf("%v\n%s", err, out)
	}
}

// TestInstallingRiggedCharacters: on a Mac with nothing installed, the rig row's Install
// installs Blender (out of blender.org's disk image, here a stand-in made with hdiutil) and
// Hunyuan3D first, then the rig Head from Chimera, whose own probe passes; a second Install
// downloads nothing; a Blender older than 5.0 doesn't count, and the rig Head says why.
func TestInstallingRiggedCharacters(t *testing.T) {
	if _, err := exec.LookPath("hdiutil"); err != nil {
		t.Skip("needs hdiutil for the stand-in Blender's disk image")
	}
	r := newInstallRig(t)
	isolateBlender(t)
	src := t.TempDir()
	fakeBlenderApp(t, src, "Blender.app", blenderPinned)
	dmg := filepath.Join(t.TempDir(), "blender.dmg")
	if out, err := exec.Command("hdiutil", "create", "-quiet", "-volname", "Blender", "-srcfolder", src, "-format", "UDZO", "-ov", dmg).CombinedOutput(); err != nil {
		t.Skipf("hdiutil can't make a disk image here: %v %s", err, out)
	}
	body, _ := os.ReadFile(dmg)
	serveBlender(t, r.host, "darwin/arm64", body)

	rig, bl := r.view("rig"), r.view("blender")
	if rig.State != "missing" || rig.Needs != "Blender, Hunyuan3D 3D shapes and the rig Head with its template (from Chimera)" ||
		bl.State != "missing" || !strings.HasPrefix(bl.Needs, "Blender 5.2.5 (") || rig.NeedGB < bl.NeedGB {
		t.Fatalf("before: %+v / %+v", rig, bl)
	}
	if err := r.app.assetTools.Install("rig"); err != nil {
		t.Fatal(err)
	}
	r.app.assetTools.mu.Lock()
	order := append([]string{r.app.assetTools.run}, r.app.assetTools.queue...)
	r.app.assetTools.mu.Unlock()
	if strings.Join(order, " ") != "blender hunyuan3d rig" && strings.Join(order, " ") != "hunyuan3d rig" && strings.Join(order, " ") != "rig" {
		t.Errorf("the queue: %v", order)
	}
	if v := r.view("rig"); v.State != "waiting" && v.State != "running" && v.State != "ready" {
		t.Errorf("the rig row while the others install: %+v", v)
	}
	if v := r.waitFor(t, "rig", "ready", "failed"); v.State != "ready" {
		t.Fatalf("after: %+v\nblender: %+v\nhunyuan3d: %+v", v, r.view("blender"), r.view("hunyuan3d"))
	}
	for _, id := range []string{"blender", "hunyuan3d"} {
		if v := r.view(id); v.State != "ready" {
			t.Errorf("%s after: %+v", id, v)
		}
	}
	exe := filepath.Join(r.home, "Applications", "Blender.app", "Contents", "MacOS", "Blender")
	if got := r.app.tools.Path("blender"); got != exe {
		t.Errorf("Chimera uses %q, not the Blender it installed", got)
	}
	if _, v, ok := r.app.blenderNow(); !ok || v != blenderPinned {
		t.Errorf("Blender now: %s %v", v, ok)
	}
	if left, _ := filepath.Glob(filepath.Join(r.home, "chimera-tools", "blender", "*")); len(left) > 0 {
		t.Errorf("the download or a part was left: %v", left)
	}
	if fileExists(filepath.Join(r.home, "Applications", "Blender.app.partial")) {
		t.Error("a half copy was left")
	}
	dir := filepath.Join(r.app.dataDir, "plugins", "rig-transfer")
	pl := r.app.tools.Plugin("rig-transfer")
	if pl == nil || !pl.Probe.Have || pl.Dir != dir || r.app.builtinHeadsRecord()["rig-transfer"] != embeddedHeadSum("rig-transfer") {
		t.Fatalf("the rig Head: %+v", pl)
	}
	reads := strings.Join(pl.Probe.Sandbox.Read, "\n")
	if !strings.Contains(reads, filepath.Join(r.home, "Applications", "Blender.app")) || !strings.Contains(reads, r.app.assetToolPaths().port) {
		t.Errorf("its sandbox doesn't read Blender and the 3D tool:\n%s", reads)
	}
	gets := r.host.gets.Load()
	if err := r.app.assetTools.Install("rig"); err != nil {
		t.Fatal(err)
	}
	r.waitFor(t, "rig", "ready")
	if r.host.gets.Load() != gets {
		t.Error("a second install downloaded again")
	}

	// a Blender older than the rig needs: the row and the rig Head both say so
	oldApp := fakeBlenderApp(t, t.TempDir(), "Blender.app", "4.2.3")
	r.app.tools.useBlender(filepath.Join(oldApp, "Contents", "MacOS", "Blender"), "Blender 4.2.3")
	if v := r.view("blender"); v.State != "missing" || !strings.Contains(v.Note, "Blender 4.2.3") || !strings.Contains(v.Note, "5.0 or newer") {
		t.Errorf("an old Blender's row: %+v", v)
	}
	pl, err := r.app.tools.refreshPlugin(dir)
	if err != nil || pl.Probe.Have || !strings.Contains(strings.Join(pl.Probe.Missing, "; "), "Chimera found Blender 4.2, and the rig needs 5.0 or newer") {
		t.Errorf("the rig Head with an old Blender: %+v %v", pl.Probe, err)
	}
}

// TestBlenderInstallsOnAPC: on Linux Blender comes from its .tar.xz and on Windows from its .zip,
// each into ~/chimera-tools/blender, checked, and used; one that can't start on Linux says which
// library it lacks and the Ubuntu package with it, and keeps the download for Try again.
func TestBlenderInstallsOnAPC(t *testing.T) {
	r := newInstallRig(t)
	isolateBlender(t)
	old := assetPlatform
	t.Cleanup(func() { assetPlatform = old })

	// Linux: a .tar.xz, unpacked with tar
	assetPlatform = "linux/amd64"
	src := t.TempDir()
	top := filepath.Join(src, "blender-5.2.5-linux-x64")
	os.MkdirAll(filepath.Join(top, "5.2", "scripts"), 0o755)
	os.WriteFile(filepath.Join(top, "blender"), []byte(fakeBlender(blenderPinned)), 0o755)
	xz := filepath.Join(t.TempDir(), "blender.tar.xz")
	if out, err := exec.Command("tar", "-cJf", xz, "-C", src, "blender-5.2.5-linux-x64").CombinedOutput(); err != nil {
		t.Skipf("this tar can't make a .tar.xz: %v %s", err, out)
	}
	body, _ := os.ReadFile(xz)
	serveBlender(t, r.host, "linux/amd64", body)
	if v := r.view("blender"); v.State != "missing" || v.Where != "this PC" {
		t.Fatalf("before, on Linux: %+v", v)
	}
	if err := r.app.assetTools.Install("blender"); err != nil {
		t.Fatal(err)
	}
	if v := r.waitFor(t, "blender", "ready", "failed"); v.State != "ready" {
		t.Fatalf("Linux: %+v", v)
	}
	exe := filepath.Join(r.home, "chimera-tools", "blender", "blender-5.2.5-linux-x64", "blender")
	if r.app.tools.Path("blender") != exe || fileExists(filepath.Join(r.home, "chimera-tools", "blender", "blender-5.2.5-linux-x64.tar.xz")) ||
		fileExists(filepath.Join(r.home, "chimera-tools", "blender", ".unpacking")) {
		t.Errorf("Linux: Chimera uses %q, or the download or unpacking was left", r.app.tools.Path("blender"))
	}

	// Windows: a .zip (findBlender, running on this Mac, can't see a blender.exe)
	assetPlatform = "windows/amd64"
	os.RemoveAll(filepath.Join(r.home, "chimera-tools", "blender"))
	r.app.tools.mu.Lock()
	delete(r.app.tools.ext, "blender")
	r.app.tools.mu.Unlock()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, body := range map[string]string{
		"blender-5.2.5-windows-x64/blender.exe":            fakeBlender(blenderPinned),
		"blender-5.2.5-windows-x64/5.2/scripts/startup.py": "# a script\n",
	} {
		hdr := &zip.FileHeader{Name: name, Method: zip.Deflate}
		hdr.SetMode(0o755)
		w, _ := zw.CreateHeader(hdr)
		w.Write([]byte(body))
	}
	zw.Close()
	serveBlender(t, r.host, "windows/amd64", buf.Bytes())
	if err := r.app.assetTools.Install("blender"); err != nil {
		t.Fatal(err)
	}
	if v := r.waitFor(t, "blender", "ready", "failed"); v.State != "ready" {
		t.Fatalf("Windows: %+v", v)
	}
	winExe := filepath.Join(r.home, "chimera-tools", "blender", "blender-5.2.5-windows-x64", "blender.exe")
	if r.app.tools.Path("blender") != winExe || !fileExists(filepath.Join(r.home, "chimera-tools", "blender", "blender-5.2.5-windows-x64", "5.2", "scripts", "startup.py")) {
		t.Errorf("Windows: Chimera uses %q, or the folders didn't come out", r.app.tools.Path("blender"))
	}

	// Linux again, a Blender that can't start: the library and its package
	assetPlatform = "linux/amd64"
	r.app.tools.mu.Lock()
	delete(r.app.tools.ext, "blender")
	r.app.tools.mu.Unlock()
	os.RemoveAll(filepath.Join(r.home, "chimera-tools", "blender"))
	os.WriteFile(filepath.Join(top, "blender"), []byte("#!/bin/sh\necho 'blender: error while loading shared libraries: libXi.so.6: cannot open shared object file: No such file or directory' >&2\nexit 127\n"), 0o755)
	if out, err := exec.Command("tar", "-cJf", xz, "-C", src, "blender-5.2.5-linux-x64").CombinedOutput(); err != nil {
		t.Fatal(err, string(out))
	}
	body, _ = os.ReadFile(xz)
	serveBlender(t, r.host, "linux/amd64", body)
	if err := r.app.assetTools.Install("blender"); err != nil {
		t.Fatal(err)
	}
	v := r.waitFor(t, "blender", "failed")
	if !strings.Contains(v.Note, "it needs libXi.so.6") || !strings.Contains(v.Note, "sudo apt install libxi6") {
		t.Errorf("a Blender that can't start: %q", v.Note)
	}
	if !strings.Contains(v.Needs, "Blender 5.2.5") {
		t.Errorf("it counts as installed: %+v", v)
	}
	// Try again, still lacking it: checked where it is, nothing downloaded or unpacked again
	placed := filepath.Join(r.home, "chimera-tools", "blender", "blender-5.2.5-linux-x64", "blender")
	gets := r.host.gets.Load()
	os.WriteFile(filepath.Join(filepath.Dir(placed), "marker"), []byte("kept"), 0o644)
	if err := r.app.assetTools.Install("blender"); err != nil {
		t.Fatal(err)
	}
	time.Sleep(200 * time.Millisecond)
	if v := r.waitFor(t, "blender", "failed"); !strings.Contains(v.Note, "libXi.so.6") || r.host.gets.Load() != gets ||
		!fileExists(filepath.Join(filepath.Dir(placed), "marker")) {
		t.Errorf("Try again lacking it: %q, downloads %d to %d", v.Note, gets, r.host.gets.Load())
	}
	// the library installed: Try again checks it and is done
	os.WriteFile(placed, []byte(fakeBlender(blenderPinned)), 0o755)
	if err := r.app.assetTools.Install("blender"); err != nil {
		t.Fatal(err)
	}
	if v := r.waitFor(t, "blender", "ready", "failed"); v.State != "ready" || r.host.gets.Load() != gets || r.app.tools.Path("blender") != placed ||
		fileExists(filepath.Join(r.home, "chimera-tools", "blender", "blender-5.2.5-linux-x64.tar.xz")) {
		t.Errorf("Try again with it: %+v, downloads %d to %d", v, gets, r.host.gets.Load())
	}
}

// TestChimeraUsesTheNewestBlender: of the Blenders here (apps, Chimera's own install, one on the
// PATH), the newest that says its version wins, each asked once; one that doesn't say comes only
// when no other does. One on the PATH that says 5.0 or newer is used whatever else there is
// (someone put it there: hydra_test.py's stand-in Blender is found that way).
func TestChimeraUsesTheNewestBlender(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	isolateBlender(t)
	fakeBlenderApp(t, systemApplications, "Blender.app", "5.0.1")
	fakeBlenderApp(t, systemApplications, "Blender 2.app", "3.6.23")
	mine := fakeBlenderApp(t, filepath.Join(home, "Applications"), "Blender 5.2.5.app", "5.2.5")
	ownDir := filepath.Join(home, "chimera-tools", "blender", "blender-5.3.0-linux-x64")
	os.MkdirAll(ownDir, 0o755)
	count := filepath.Join(t.TempDir(), "asked")
	own := filepath.Join(ownDir, "blender")
	os.WriteFile(own, []byte("#!/bin/sh\necho x >> '"+count+"'\necho 'Blender 5.3.0'\n"), 0o755)
	look := func() (p, v string) { // a stand-in slow to start on a busy computer is asked again, as Chimera does (tools_pace.go)
		for range 3 {
			silent := saidNothing.Load()
			if p, v = findBlender(); saidNothing.Load() == silent {
				break
			}
		}
		return p, v
	}
	if p, v := look(); p != own || v != "Blender 5.3.0" {
		t.Fatalf("found %s (%s), want Chimera's own 5.3.0", p, v)
	}
	look()
	if b, _ := os.ReadFile(count); strings.Count(string(b), "x") != 1 {
		t.Errorf("asked its version %d times", strings.Count(string(b), "x"))
	}
	os.Remove(own)
	if p, v := look(); p != filepath.Join(mine, "Contents", "MacOS", "Blender") || v != "Blender 5.2.5" {
		t.Errorf("without it: %s (%s)", p, v)
	}
	// one on the PATH that says nothing loses to those that say
	bin := t.TempDir()
	os.WriteFile(filepath.Join(bin, "blender"), []byte("#!/bin/sh\nexit 0\n"), 0o755)
	t.Setenv("PATH", bin+":/usr/bin:/bin")
	if _, v := look(); v != "Blender 5.2.5" {
		t.Errorf("a Blender that says nothing won: %s", v)
	}
	// one on the PATH that's too old loses too; one of 5.0 or newer is used, newer ones or not
	os.WriteFile(filepath.Join(bin, "blender"), []byte("#!/bin/sh\necho 'Blender 4.2.3 LTS'\n"), 0o755)
	if _, v := look(); v != "Blender 5.2.5" {
		t.Errorf("a PATH Blender too old for Chimera won: %s", v)
	}
	os.Remove(filepath.Join(bin, "blender"))
	os.WriteFile(filepath.Join(bin, "blender"), []byte("#!/bin/sh\necho 'Blender 5.0.1'\n"), 0o755)
	if p, v := look(); p != filepath.Join(bin, "blender") || v != "Blender 5.0.1" {
		t.Errorf("the PATH's Blender 5.0.1 lost: %s (%s)", p, v)
	}
	os.Remove(filepath.Join(bin, "blender"))
	os.WriteFile(filepath.Join(bin, "blender"), []byte("#!/bin/sh\nexit 0\n"), 0o755)
	os.RemoveAll(filepath.Join(home, "Applications"))
	os.RemoveAll(systemApplications)
	if p, v := look(); p != filepath.Join(bin, "blender") || v != "Blender" {
		t.Errorf("alone, it's used anyway: %s (%s)", p, v)
	}
}

// fakeUVLinux is uv on a pretend Linux PC: a venv gets bin/python, which answers the CUDA
// question with $FAKE_CUDA_JSON and runs the real Python for anything else.
const fakeUVLinux = `#!/bin/sh
echo "$@" >> "$FAKE_UV_LOG"
for last; do :; done
case "$1" in
--version) echo "uv 0.13.5 (fake)";;
venv)
  mkdir -p "$last/bin"
  printf '#!/bin/sh\ncase "$*" in *torch.cuda*) echo "$FAKE_CUDA_JSON";; *) exec "$FAKE_PY" "$@";; esac\n' > "$last/bin/python"
  chmod 755 "$last/bin/python";;
pip) [ -n "$FAKE_PIP_FAILS" ] && { echo "error: no wheels" >&2; exit 2; };;
esac
exit 0
`

// TestInstallingOnALinuxPC: a Linux PC takes the Windows PC's route with bin/python and uv's
// Linux build, its rig Head gets the PC's 3D Head, and Heads waiting for an OK there point to
// bubblewrap.
func TestInstallingOnALinuxPC(t *testing.T) {
	r := newInstallRig(t)
	old := assetPlatform
	assetPlatform = "linux/amd64"
	t.Cleanup(func() { assetPlatform = old })
	oldIdx := torchIndexWin
	torchIndexWin = r.host.srv.URL + "/whl/cu126"
	t.Cleanup(func() { torchIndexWin = oldIdx })
	t.Setenv("ZIMAGE_WIN_DIR", "")
	t.Setenv("HUNYUAN3D_WIN_DIR", "")
	t.Setenv("FAKE_CUDA_JSON", fakeCUDA)
	if err := os.WriteFile(r.app.assetTools.uvOverride, []byte(fakeUVLinux), 0o755); err != nil {
		t.Fatal(err)
	}
	p := r.app.assetToolPaths()
	if filepath.Base(p.uv) != "uv" || pcVenvPython(p.zimageWin) != filepath.Join(p.zimageWin, "venv", "bin", "python") {
		t.Fatalf("paths: %s, %s", p.uv, pcVenvPython(p.zimageWin))
	}
	var ids []string
	for _, v := range r.app.assetTools.Views() {
		if v.ID == dustSpec.ID || v.ID == "edit" || v.ID == "songs" {
			continue // Dust 3D: on Macs only, once it's tried (asset_tools_dust_test.go), as for changed pictures and songs (asset_tools_songs_test.go)
		}
		ids = append(ids, v.ID)
		if v.Where != "this PC" || v.State == "unsupported" {
			t.Errorf("%s on a Linux PC: %+v", v.ID, v)
		}
	}
	if strings.Join(ids, " ") != "zimage hunyuan3d trellis rig scenes blender chimera3d rembg" {
		t.Errorf("the rows: %v", ids)
	}
	for _, id := range []string{"zimage", "hunyuan3d"} {
		if err := r.app.assetTools.Install(id); err != nil {
			t.Fatal(err)
		}
	}
	zv := r.waitFor(t, "zimage", "ready", "failed")
	hv := r.waitFor(t, "hunyuan3d", "ready", "failed")
	if zv.State != "ready" || hv.State != "ready" {
		t.Fatalf("after: %+v / %+v", zv, hv)
	}
	logged, _ := os.ReadFile(r.log)
	for _, dir := range []string{p.zimageWin, p.hunyuanWin} {
		py := filepath.Join(dir, "venv", "bin", "python")
		for _, want := range []string{
			"pip install --python " + py + " --index-url " + torchIndexWin + " torch==2.14.1+cu126 torchvision==0.29.1+cu126",
			"pip install --python " + py + " -r " + filepath.Join(dir, ".chimera-requirements.txt"),
		} {
			if !strings.Contains(string(logged), want) {
				t.Errorf("uv wasn't asked %q:\n%s", want, logged)
			}
		}
	}
	if b, _ := os.ReadFile(filepath.Join(p.hunyuanWin, ".chimera-requirements.txt")); string(b) != hunyuanWinLock ||
		!strings.Contains(string(b), "msvc-runtime==14.44.35112 ; sys_platform == \"win32\"") {
		t.Error("the 3D tool's list doesn't keep msvc-runtime to Windows")
	}
	for _, id := range []string{"zimage-win", "hunyuan3d-win"} {
		if pl := r.app.tools.Plugin(id); pl == nil || !pl.Probe.Have {
			t.Errorf("%s isn't ready: %+v", id, pl)
		}
	}
	dir, err := r.app.installBuiltinHead("rig-transfer")
	if err != nil {
		t.Fatal(err)
	}
	want, _ := builtinHeads.ReadFile("builtin-heads/hunyuan3d-win/run.py")
	if got, _ := os.ReadFile(filepath.Join(dir, "shape3d", "run.py")); !bytes.Equal(got, want) {
		t.Error("the rig Head's shape3d/ isn't the PC's 3D Head")
	}
	r.app.tools.mu.Lock()
	r.app.tools.plugins["zimage-win"].Err = noSandboxNote()
	r.app.tools.plugins["hunyuan3d-win"].Err = noSandboxNote()
	r.app.tools.mu.Unlock()
	if v := r.view("zimage"); v.State != "allow" || !strings.Contains(v.Note, "bubblewrap") {
		t.Errorf("waiting for the OK on Linux: %+v", v)
	}
	// a 3D tool waiting for the OK is installed: the rig row doesn't ask for it again
	os.RemoveAll(dir)
	if v := r.view("rig"); v.Needs != "Blender and the rig Head with its template (from Chimera)" {
		t.Errorf("the rig row with the 3D tool waiting for the OK: %+v", v)
	}
}

// TestChimeraFetchesItsOwnUVOnLinux: uv from its Linux build, checked.
func TestChimeraFetchesItsOwnUVOnLinux(t *testing.T) {
	if assetToolsUnsupported() != "" {
		t.Skip("Macs with Apple silicon only")
	}
	h := newFakeHost(t)
	pointAt(t, h)
	old := assetPlatform
	assetPlatform = "linux/amd64"
	defer func() { assetPlatform = old }()
	tgz := tarGz(t, "uv-x86_64-unknown-linux-gnu", map[string]string{
		"uv": "#!/bin/sh\necho 'uv " + uvVersion + " (fake)'\n", "uvx": "#!/bin/sh\n", "README.md": "not wanted",
	}, nil)
	h.paths["/astral-sh/uv/releases/download/"+uvVersion+"/uv-x86_64-unknown-linux-gnu.tar.gz"] = tgz
	oldSize, oldSum := uvLinuxSize, uvLinuxSHA256
	defer func() { uvLinuxSize, uvLinuxSHA256 = oldSize, oldSum }()
	uvLinuxSize, uvLinuxSHA256 = int64(len(tgz)), sha256Hex(tgz)
	a := &App{dataDir: t.TempDir(), subs: map[chan struct{}]struct{}{}}
	p := a.assetToolPaths()
	got, err := NewAssetTools(a).uvPath(context.Background(), p, &assetJobRun{})
	if err != nil || got != p.uv || filepath.Base(got) != "uv" {
		t.Fatalf("uv: %q, %v", got, err)
	}
	if fileExists(filepath.Join(filepath.Dir(p.uv), "README.md")) {
		t.Error("more came with it")
	}
}

// TestGPUHeadsSeeTheNVIDIACardInBubblewrap: a Head that needs the GPU gets the NVIDIA device
// nodes that exist (each card's, the control, memory and mode-setting ones), after bubblewrap
// makes its own /dev; nothing else gets them, and nvidia-caps (a folder of root-only nodes) isn't
// passed.
func TestGPUHeadsSeeTheNVIDIACardInBubblewrap(t *testing.T) {
	dev := t.TempDir()
	old := devDir
	devDir = dev
	t.Cleanup(func() { devDir = old })
	for _, n := range []string{"nvidia0", "nvidia1", "nvidiactl", "nvidia-uvm", "nvidia-modeset", "null"} {
		os.WriteFile(filepath.Join(dev, n), nil, 0o666)
	}
	os.MkdirAll(filepath.Join(dev, "nvidia-caps"), 0o755)
	run := t.TempDir()
	argv := strings.Join(bwrapArgs("bwrap", "python3", []string{"run.py"}, nil, []string{run}, nil, false, true), " ")
	var binds []string
	for _, n := range []string{"nvidia0", "nvidia1", "nvidiactl", "nvidia-uvm", "nvidia-modeset"} {
		binds = append(binds, "--dev-bind "+filepath.Join(dev, n)+" "+filepath.Join(dev, n))
	}
	if !strings.Contains(argv, "--dev /dev "+strings.Join(binds, " ")+" --proc /proc") {
		t.Errorf("the card's nodes aren't passed in after --dev /dev:\n%s", argv)
	}
	if strings.Contains(argv, "nvidia-caps") || strings.Contains(argv, "uvm-tools") || strings.Contains(argv, filepath.Join(dev, "null")) {
		t.Errorf("more than the card's nodes that exist:\n%s", argv)
	}
	if plain := strings.Join(bwrapArgs("bwrap", "python3", []string{"run.py"}, nil, []string{run}, nil, false, false), " "); strings.Contains(plain, "--dev-bind") {
		t.Errorf("a Head that doesn't need the GPU got it:\n%s", plain)
	}
}

// TestAHomeFolderBlenderStaysReadable: Chimera's own Blender runs (turntables, script checks) see a
// Blender unpacked in the home folder, which the Linux script sandbox hides otherwise, but never a
// home folder itself or a folder right in one.
func TestAHomeFolderBlenderStaysReadable(t *testing.T) {
	t.Setenv("HOME", "/home/tester")
	for name, want := range map[string]string{
		"/home/tester/chimera-tools/blender/blender-5.2.5-linux-x64/blender": "/home/tester/chimera-tools/blender/blender-5.2.5-linux-x64",
		"/home/tester/Downloads/blender-5.2.5-linux-x64/blender":             "/home/tester/Downloads/blender-5.2.5-linux-x64",
		"/home/tester/.local/bin/uv":                                         "",
		"/home/tester/blender":                                               "",
		"/home/other/apps/blender-5/blender":                                 "/home/other/apps/blender-5",
		"/home/other/blender-5/blender":                                      "",
		"/usr/bin/blender":                                                   "",
		"/opt/blender-5.2.5/blender":                                         "",
	} {
		if got := linuxToolBind(name); got != want {
			t.Errorf("%s: %q, want %q", name, got, want)
		}
	}
	argv := strings.Join(bwrapScriptArgs("/usr/bin/bwrap", "/home/tester/chimera-tools/blender/blender-5.2.5-linux-x64/blender", []string{"-b"}, "/tmp/run"), " ")
	if !strings.Contains(argv, "--tmpfs /home/tester --ro-bind /home/tester/chimera-tools/blender/blender-5.2.5-linux-x64 /home/tester/chimera-tools/blender/blender-5.2.5-linux-x64 --bind /tmp/run /tmp/run") {
		t.Errorf("the script sandbox hides the Blender it runs:\n%s", argv)
	}
}
