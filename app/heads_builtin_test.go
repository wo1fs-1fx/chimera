package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

// buildMixxer fills dir as a chimeraMX folder: the code the app is built from, the toolkit, and
// the apps built in it, each with its own Python.
func buildMixxer(t *testing.T, dir string, apps ...string) {
	t.Helper()
	files := []string{"build/build_app.py", "agent/toolkit/mixxer", "agent/toolkit/toolkit.py"}
	for _, app := range apps {
		files = append(files, app+"/Contents/MacOS/Mixxer", app+"/Contents/Resources/5.2/python/bin/python3.13")
	}
	for _, f := range files {
		p := filepath.Join(dir, filepath.FromSlash(f))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
}

// fakeMixxer makes a home folder with a chimeraMX folder called name on its Desktop, the apps
// built in it, and points HOME there; it returns the folder.
func fakeMixxer(t *testing.T, name string, apps ...string) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("MIXXER_HOME", "")
	t.Setenv("MIXXER_APP", "")
	mx := filepath.Join(home, "Desktop", name)
	buildMixxer(t, mx, apps...)
	return mx
}

// realMixxer says whether this Mac has the real app in /Applications, which the made-up home
// folder HOME points to doesn't hide.
func realMixxer() bool { return findMixxerApp("") != "" }

// mixxerProbe is what the Head itself finds (run.py --probe) with the test's home folder.
func mixxerProbe(t *testing.T) pluginProbe {
	t.Helper()
	py, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("no python3 to run the Head with")
	}
	cmd := exec.Command(py, filepath.Join("heads", "mixxer", "run.py"), "--probe")
	cmd.Env = append(os.Environ(), "PYTHONDONTWRITEBYTECODE=1")
	out, err := cmd.Output()
	var pr pluginProbe
	if err != nil || json.Unmarshal(lastJSONLine(out), &pr) != nil {
		t.Fatalf("run.py --probe: %v\n%s", err, out)
	}
	return pr
}

// olderMixxerHead turns the installed Head into an older copy, as if an earlier Chimera had put
// it there.
func olderMixxerHead(t *testing.T, data string) {
	t.Helper()
	dir := filepath.Join(data, "plugins", "mixxer")
	if err := os.WriteFile(filepath.Join(dir, "run.py"), []byte("# an older run.py\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	st := loadHeadsState(data)
	st.Builtins["mixxer"] = headHash(os.DirFS(dir))
	b, _ := json.Marshal(st)
	if err := os.WriteFile(headsStatePath(data), b, 0o644); err != nil {
		t.Fatal(err)
	}
}

// Mixxer is called chimeraMX since its version 57. Chimera and the Head itself find the folder and
// the app under the new names, and still under the old ones.
func TestMixxerIsFoundUnderItsNewNamesAndItsOldOnes(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("chimeraMX runs on Macs only")
	}
	for _, c := range []struct{ folder, app string }{
		{"chimeraMX", "ChimeraMX.app"},      // a clone of the repository
		{"chimeraMX-main", "ChimeraMX.app"}, // its zip from GitHub, unpacked
		{"Mixxer", "Mixxer.app"},            // both from before version 57
		{"Mixxer", "ChimeraMX.app"},         // the folder from before, the app built since
	} {
		t.Run(c.folder+" with "+c.app, func(t *testing.T) {
			mx := fakeMixxer(t, c.folder, c.app)
			if ok, why := mixxerHere(); !ok {
				t.Fatalf("Chimera doesn't find it: %s", why)
			}
			home, _ := findMixxerCheckout()
			app := findMixxerApp(home)
			if home != mx || (app != filepath.Join(mx, c.app) && !realMixxer()) {
				t.Fatalf("Chimera found %q and %q", home, app)
			}
			if got := installBuiltinHeads(t.TempDir()); !slices.Equal(got, []string{"mixxer"}) {
				t.Fatalf("installed %v, want the mixxer Head", got)
			}
			if pr := mixxerProbe(t); !pr.Have || !slices.Contains(pr.Sandbox.Read, home) || !slices.Contains(pr.Sandbox.Read, app) {
				t.Fatalf("the Head itself should find %q and %q too: %+v", home, app, pr)
			}
		})
	}
}

// With both names there, the new one is used: the app, in a folder that kept the one from before,
// and the folder.
func TestMixxersNewNamesComeBeforeItsOldOnes(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("chimeraMX runs on Macs only")
	}
	check := func(mx string) {
		t.Helper()
		home, _ := findMixxerCheckout()
		app := findMixxerApp(home)
		if home != mx || app != filepath.Join(mx, "ChimeraMX.app") {
			t.Fatalf("Chimera found %q and %q, want %s and its ChimeraMX.app", home, app, mx)
		}
		if pr := mixxerProbe(t); !pr.Have || !slices.Contains(pr.Sandbox.Read, home) || !slices.Contains(pr.Sandbox.Read, app) {
			t.Fatalf("the Head itself should find %q and %q too: %+v", home, app, pr)
		}
	}
	check(fakeMixxer(t, "Mixxer", "Mixxer.app", "ChimeraMX.app"))
	newer := filepath.Join(os.Getenv("HOME"), "Developer", "chimeraMX")
	buildMixxer(t, newer, "ChimeraMX.app")
	check(newer)
}

// What's missing: in Chimera's log, and in the Head's own words, which every computer in the
// network sees (so no home folder's name in them).
func TestMixxerHeadSaysWhatIsMissing(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("chimeraMX runs on Macs only")
	}
	// A copy without the toolkit, its app built: only the toolkit is missing.
	mx := fakeMixxer(t, "chimeraMX", "ChimeraMX.app")
	if err := os.RemoveAll(filepath.Join(mx, "agent")); err != nil {
		t.Fatal(err)
	}
	if ok, why := mixxerHere(); ok || !strings.HasPrefix(why, mx+" has no toolkit (agent/toolkit/mixxer)") {
		t.Fatalf("without the toolkit: %v %q", ok, why)
	}
	if pr := mixxerProbe(t); pr.Have || len(pr.Missing) != 1 || !strings.HasPrefix(pr.Missing[0], "~/Desktop/chimeraMX has no toolkit (agent/toolkit/mixxer)") {
		t.Fatalf("without the toolkit, the Head says %q", pr.Missing)
	}
	// Nothing there at all: where it looked, and where to get it.
	t.Setenv("HOME", t.TempDir())
	if ok, why := mixxerHere(); ok || !strings.Contains(why, "no chimeraMX folder") {
		t.Fatalf("without the folder: %v %q", ok, why)
	}
	if pr := mixxerProbe(t); pr.Have || len(pr.Missing) == 0 || !strings.HasPrefix(pr.Missing[0], "chimeraMX (called Mixxer before its version 57) isn't in ") ||
		!strings.Contains(pr.Missing[0], "https://github.com/wo1fs-1fx/chimeraMX,") {
		t.Fatalf("without the folder, the Head says %q", pr.Missing)
	}
	// The folder with its toolkit, the app not built yet.
	mx = fakeMixxer(t, "chimeraMX")
	if realMixxer() {
		t.Skip("this Mac has the app in /Applications")
	}
	if ok, why := mixxerHere(); ok || why != "ChimeraMX.app isn't built (python3 build/build_app.py in "+mx+")" {
		t.Fatalf("without the app: %v %q", ok, why)
	}
	if pr := mixxerProbe(t); pr.Have || !slices.Equal(pr.Missing, []string{"ChimeraMX.app isn't built: run python3 build/build_app.py in ~/Desktop/chimeraMX, or set MIXXER_APP"}) {
		t.Fatalf("without the app, the Head says %q", pr.Missing)
	}
}

// A request may call it by either name: the Head is the first pick for both, ahead of one that
// makes videos from words, and neither name is taken for a word about the look.
func TestMixxerHeadAnswersToBothNames(t *testing.T) {
	m, _, err := readManifest(filepath.Join("heads", "mixxer"))
	if err != nil {
		t.Fatal(err)
	}
	h, asker := poolHub(t, append(poolHeads(t), poolHead{Device: "FX1", PluginInfo: PluginInfo{ID: m.ID, Name: m.Name, Version: m.Version,
		Summary: m.Summary, WhenToUse: m.WhenToUse, WhenNotToUse: m.WhenNotToUse, Tags: m.Tags, TaskKinds: m.TaskKinds,
		Accepts: m.Accepts, Produces: m.Produces, OptionalInput: m.OptionalInput, Have: true}}), true)
	var asked []string
	for _, name := range []string{"Mixxer", "chimeraMX"} {
		q := "make a " + name + " video of Nightfall with dark storm clouds"
		if got := h.pluginCandidatesLocked(asker, q, "", false, pluginScope{}); firstID(got) != "mixxer" {
			t.Errorf("%q: %s", q, showRanked(got))
		}
		asked = append(asked, q)
	}
	py, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("no python3 to run the Head with")
	}
	cmd := exec.Command(py, append([]string{"-c", `import sys
sys.path.insert(0, "heads/mixxer")
import run
for q in sys.argv[1:]:
    print(run.style_prompt(q, ["Nightfall"]))`}, asked...)...)
	cmd.Env = append(os.Environ(), "PYTHONDONTWRITEBYTECODE=1")
	if out, err := cmd.CombinedOutput(); err != nil || string(out) != "dark storm clouds\ndark storm clouds\n" {
		t.Errorf("the words about the look: %v\n%s", err, out)
	}
}

func TestBuiltinMixxerHeadInstallsWhereMixxerIs(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("chimeraMX runs on Macs only")
	}
	fakeMixxer(t, "chimeraMX", "ChimeraMX.app")
	data := t.TempDir()
	if got := installBuiltinHeads(data); !slices.Equal(got, []string{"mixxer"}) {
		t.Fatalf("installed %v, want the mixxer Head", got)
	}
	dir := filepath.Join(data, "plugins", "mixxer")
	m, _, err := readManifest(dir)
	if err != nil {
		t.Fatal(err)
	}
	if m.ID != "mixxer" || m.Network != "local-ports" || !slices.Equal(m.LocalPorts, []int{11434}) || m.Lend == nil || *m.Lend {
		t.Fatalf("the Head's manifest: %+v", m)
	}
	if !slices.Contains(pluginDirs(data), resolved(dir)) {
		t.Fatalf("Chimera doesn't find the installed Head: %v", pluginDirs(data))
	}
	for _, f := range []string{"run.py", "song-folders.txt", "README.md"} {
		if !fileExists(filepath.Join(dir, f)) {
			t.Fatalf("%s wasn't installed", f)
		}
	}
	if got := installBuiltinHeads(data); len(got) != 0 {
		t.Fatalf("an up-to-date Head was installed again: %v", got)
	}
	// Running it by hand leaves a __pycache__: that isn't a change of the person's.
	os.MkdirAll(filepath.Join(dir, "__pycache__"), 0o755)
	os.WriteFile(filepath.Join(dir, "__pycache__", "run.cpython-39.pyc"), []byte("compiled"), 0o644)
	if headHash(os.DirFS(dir)) != loadHeadsState(data).Builtins["mixxer"] {
		t.Fatal("a __pycache__ folder made the Head look changed")
	}

	// An older copy Chimera put there is updated, and the person's song folders stay.
	mine := []byte("~/Music/My Mixes\n")
	if err := os.WriteFile(filepath.Join(dir, "song-folders.txt"), mine, 0o644); err != nil {
		t.Fatal(err)
	}
	olderMixxerHead(t, data)
	if got := installBuiltinHeads(data); !slices.Equal(got, []string{"mixxer"}) {
		t.Fatalf("the older copy wasn't updated: %v", got)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "run.py")); strings.HasPrefix(string(b), "# an older") {
		t.Fatal("run.py is still the older one")
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "song-folders.txt")); string(b) != string(mine) {
		t.Fatalf("the person's song folders were replaced: %q", b)
	}

	// One the person changed is theirs.
	edited := []byte("# my own run.py\n")
	os.WriteFile(filepath.Join(dir, "run.py"), edited, 0o644)
	if got := installBuiltinHeads(data); len(got) != 0 {
		t.Fatalf("a Head the person changed was replaced: %v", got)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "run.py")); string(b) != string(edited) {
		t.Fatal("the person's run.py was replaced")
	}

	// One they deleted stays deleted.
	os.RemoveAll(dir)
	if got := installBuiltinHeads(data); len(got) != 0 || fileExists(dir) {
		t.Fatalf("a deleted Head came back: %v", got)
	}
	if !slices.Contains(loadHeadsState(data).Removed, "mixxer") {
		t.Fatal("heads.json doesn't remember the deleted Head")
	}
	if entries, _ := os.ReadDir(filepath.Join(data, "plugins")); len(entries) != 0 {
		t.Fatalf("something was left in the heads folder: %v", entries)
	}
}

// A copy Chimera put there is brought up to date where chimeraMX isn't found any more too: that
// copy is what looks for it and says what's missing.
func TestInstalledMixxerHeadIsUpdatedWithoutMixxer(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("chimeraMX runs on Macs only")
	}
	fakeMixxer(t, "chimeraMX", "ChimeraMX.app")
	data := t.TempDir()
	installBuiltinHeads(data)
	olderMixxerHead(t, data)
	t.Setenv("HOME", t.TempDir()) // chimeraMX is gone
	if got := installBuiltinHeads(data); !slices.Equal(got, []string{"mixxer"}) {
		t.Fatalf("the older copy wasn't updated: %v", got)
	}
	dir := filepath.Join(data, "plugins", "mixxer")
	if headHash(os.DirFS(dir)) != loadHeadsState(data).Builtins["mixxer"] {
		t.Fatal("heads.json doesn't hold the updated copy's hash")
	}
	if got := installBuiltinHeads(data); len(got) != 0 {
		t.Fatalf("an up-to-date Head was installed again: %v", got)
	}
	// One the person changed stays theirs, and one they deleted isn't put back.
	edited := []byte("# my own run.py\n")
	os.WriteFile(filepath.Join(dir, "run.py"), edited, 0o644)
	if got := installBuiltinHeads(data); len(got) != 0 {
		t.Fatalf("a Head the person changed was replaced: %v", got)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "run.py")); string(b) != string(edited) {
		t.Fatal("the person's run.py was replaced")
	}
	os.RemoveAll(dir)
	if got := installBuiltinHeads(data); len(got) != 0 || fileExists(dir) {
		t.Fatalf("a deleted Head came back: %v", got)
	}
	fakeMixxer(t, "chimeraMX", "ChimeraMX.app") // and chimeraMX is back
	if got := installBuiltinHeads(data); len(got) != 0 || fileExists(dir) {
		t.Fatalf("a deleted Head came back with chimeraMX: %v", got)
	}
}

func TestBuiltinMixxerHeadNeedsABuiltMixxer(t *testing.T) {
	fakeMixxer(t, "chimeraMX") // the folder and its toolkit, but no app
	data := t.TempDir()
	if got := installBuiltinHeads(data); len(got) != 0 && !realMixxer() {
		t.Fatalf("installed %v without a built ChimeraMX.app", got)
	}
	data = t.TempDir()
	t.Setenv("HOME", t.TempDir()) // no chimeraMX at all
	if got := installBuiltinHeads(data); len(got) != 0 || fileExists(filepath.Join(data, "plugins", "mixxer")) {
		t.Fatalf("installed %v without Mixxer", got)
	}
	// A Head of the person's own called mixxer is never touched.
	mx := fakeMixxer(t, "chimeraMX", "ChimeraMX.app")
	own := filepath.Join(data, "plugins", "mixxer")
	os.MkdirAll(own, 0o755)
	os.WriteFile(filepath.Join(own, "plugin.json"), []byte(`{"chimera_plugin":1,"id":"mixxer","entry":"run.py"}`), 0o644)
	if got := installBuiltinHeads(data); len(got) != 0 {
		t.Fatalf("the person's own mixxer Head was replaced: %v", got)
	}
	// MIXXER_HOME names a folder elsewhere, MIXXER_APP an app.
	t.Setenv("HOME", t.TempDir())
	t.Setenv("MIXXER_HOME", mx)
	if ok, why := mixxerHere(); runtime.GOOS == "darwin" && !ok {
		t.Fatalf("MIXXER_HOME wasn't used: %s", why)
	}
	app := filepath.Join(t.TempDir(), "Elsewhere.app")
	buildMixxer(t, filepath.Dir(app), "Elsewhere.app")
	t.Setenv("MIXXER_APP", app)
	if got := findMixxerApp(mx); got != app {
		t.Fatalf("MIXXER_APP wasn't used: %q", got)
	}
}

func TestLocalPortsManifest(t *testing.T) {
	dir := t.TempDir()
	try := func(m string) (PluginManifest, error) {
		os.WriteFile(filepath.Join(dir, "plugin.json"), []byte(m), 0o644)
		m2, _, err := readManifest(dir)
		return m2, err
	}
	if m, err := try(`{"id":"ok-head","entry":"run.py","network":"Local-Ports","local_ports":[11434]}`); err != nil || m.Network != "local-ports" {
		t.Fatalf("local-ports refused: %+v %v", m, err)
	}
	for _, bad := range []string{
		`{"id":"ok-head","entry":"run.py","network":"local-ports","local_ports":[0]}`,
		`{"id":"ok-head","entry":"run.py","network":"local-ports","local_ports":[70000]}`,
		`{"id":"ok-head","entry":"run.py","network":"local-ports","local_ports":[1,2,3,4,5,6,7,8,9]}`,
		`{"id":"ok-head","entry":"run.py","network":"localhost","local_ports":[11434]}`,
		`{"id":"ok-head","entry":"run.py","network":"internet"}`,
	} {
		if _, err := try(bad); err == nil {
			t.Fatalf("accepted %s", bad)
		}
	}
}

func TestLocalPortsSandboxProfile(t *testing.T) {
	nw := pluginNet{Local: true, Only: []int{50123, 11434}, Deny: []int{7470, 7480}}
	p := macPluginSandboxProfile("/usr/bin/python3", nil, []string{t.TempDir()}, nil, nw)
	lines := strings.Split(p, "\n")
	at := func(line string) int {
		t.Helper()
		for i, l := range lines {
			if l == line {
				return i
			}
		}
		t.Fatalf("the profile lacks %s:\n%s", line, p)
		return -1
	}
	deny := at("(deny network*)")
	own := at(`(allow network-bind network-inbound (local ip "localhost:50123"))`)
	at(`(allow network-outbound (remote ip "localhost:50123"))`)
	ollama := at(`(allow network-outbound (remote ip "localhost:11434"))`)
	never := at(`(deny network-outbound (remote ip "localhost:7470") (remote ip "localhost:7480"))`)
	at(`(deny network-bind network-inbound (local ip "localhost:7470") (local ip "localhost:7480"))`)
	unix := at("(deny network* (remote unix-socket))")
	if !(deny < own && own < ollama && ollama < never && never < unix) {
		t.Fatalf("later rules win: deny all, allow the ports, then deny Chimera's and Unix sockets:\n%s", p)
	}
	if strings.Contains(p, "localhost:*") || strings.Contains(p, "(allow network* (remote unix-socket))") {
		t.Fatalf("a local-ports Head reaches only its ports:\n%s", p)
	}
	// "localhost" Heads keep every local server and Unix socket, but never Chimera's own ports.
	wide := macPluginSandboxProfile("/usr/bin/python3", nil, []string{t.TempDir()}, nil, pluginNet{Local: true, Deny: []int{7470}})
	if !strings.Contains(wide, `(allow network-outbound (remote ip "localhost:*"))`) || strings.Index(wide, `(allow network-outbound (remote ip "localhost:*"))`) > strings.Index(wide, `(deny network-outbound (remote ip "localhost:7470")`) {
		t.Fatalf("a localhost Head: every local port, then Chimera's denied:\n%s", wide)
	}
	if s := sandboxHowNet(nw); runtime.GOOS == "darwin" && !strings.Contains(s, "50123 and 11434 only") {
		t.Fatalf("the log line should name the ports: %s", s)
	}
}

func TestHeadPortsAreFreeAndOwn(t *testing.T) {
	a, err := takeHeadPort(nil)
	if err != nil {
		t.Fatal(err)
	}
	defer releaseHeadPort(a)
	b, err := takeHeadPort([]int{a})
	if err != nil {
		t.Fatal(err)
	}
	if a == b {
		t.Fatalf("two running Heads got the same port %d", a)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(b))
	if err != nil {
		t.Fatalf("the port handed out isn't free: %v", err)
	}
	ln.Close()
	releaseHeadPort(b)
	app := &App{uiPort: 7490, hubPortFlag: 0, cfg: Config{HostPort: 7481}}
	own := app.ownPorts()
	for _, p := range []int{7470, 7474, 7480, 7481, 7490, 7494} {
		if !slices.Contains(own, p) {
			t.Fatalf("Chimera's own ports %v lack %d", own, p)
		}
	}
}

func TestHeadLendSwitch(t *testing.T) {
	no := false
	m := PluginManifest{ID: "mixxer", Lend: &no}
	if headLendChoice(Config{LendPlugins: true}, m) {
		t.Fatal(`"lend": false should keep the Head back until its owner lends it`)
	}
	if !headLendChoice(Config{HeadLending: map[string]bool{"mixxer": true}}, m) {
		t.Fatal("the owner's choice should win over plugin.json")
	}
	if headLendChoice(Config{HeadLending: map[string]bool{"zimage-mac": false}}, PluginManifest{ID: "zimage-mac"}) {
		t.Fatal("a Head the owner kept back is lent")
	}
	if !headLendChoice(Config{}, PluginManifest{ID: "zimage-mac"}) {
		t.Fatal("a Head is lent with the rest by default")
	}

	// The hub: a Head kept back runs only for its owner's own requests.
	kept := shadowPlugin
	kept.NotLent = true
	h, asker := testHubWithPlugins(t, kept)
	if got := h.pluginCandidatesLocked(asker, "shadow", "image/png", false, pluginScope{}); len(got) != 0 {
		t.Fatalf("a Head its owner keeps back was offered to someone else: %+v", got)
	}
	st := &hubStep{Kind: "run_plugin", Plugin: kept.ID, RequesterOwner: "Sam", Exclude: map[string]bool{}}
	if _, _, ok := h.fits(h.st.Devices["w"], st); ok {
		t.Fatal("fits must refuse another owner's step for a Head kept back")
	}
	st.RequesterOwner = "Alex"
	if _, _, ok := h.fits(h.st.Devices["w"], st); !ok {
		t.Fatal("the owner's own step should still fit")
	}
	owner := &hubDevice{ID: "o", Name: "Alex's laptop", Owner: "Alex", online: true, lastSeen: time.Now()}
	h.st.Devices["o"] = owner
	if got := h.pluginCandidatesLocked(owner, "shadow", "image/png", false, pluginScope{}); len(got) != 1 {
		t.Fatalf("the owner's own computers should still see it: %+v", got)
	}
	b, _ := json.Marshal(shadowPlugin)
	if strings.Contains(string(b), "not_lent") {
		t.Fatalf("a lent Head says nothing new to an older hub: %s", b)
	}
}

// TestSandboxNetProbe runs inside a Head's sandbox for TestLocalPortsSandboxLive: it tries
// the network and prints what worked.
func TestSandboxNetProbe(t *testing.T) {
	args := flag.Args()
	if len(args) < 5 || args[0] != "sandbox-net-probe" {
		t.Skip("only runs inside the sandbox for TestLocalPortsSandboxLive")
	}
	res := map[string]string{}
	say := func(k string, err error) {
		if err == nil {
			res[k] = "ok"
		} else if errors.Is(err, syscall.EPERM) || strings.Contains(err.Error(), "operation not permitted") {
			res[k] = "refused"
		} else {
			res[k] = err.Error()
		}
	}
	own, other, chimera, sock := args[1], args[2], args[3], args[4]
	// Out to another computer: a call that isn't refused runs into its time limit (nothing answers at
	// an address kept for examples). Once as any program calls, once from the port that's its own.
	for k, from := range map[string]net.Addr{"dial away": nil, "dial away from own": &net.TCPAddr{Port: atoiOr(own)}} {
		d := net.Dialer{Timeout: 700 * time.Millisecond, LocalAddr: from}
		c, err := d.Dial("tcp4", "192.0.2.1:80")
		say(k, err)
		if err == nil {
			c.Close()
		}
	}
	u, err := net.Dial("udp4", "192.0.2.1:53")
	if err == nil {
		_, err = u.Write([]byte("x"))
		u.Close()
	}
	say("send away", err)
	ln, err := net.Listen("tcp", "127.0.0.1:"+own)
	say("listen own", err)
	if err == nil {
		go func() {
			for {
				c, err := ln.Accept()
				if err != nil {
					return
				}
				c.Close()
			}
		}()
		c, err := net.DialTimeout("tcp", "localhost:"+own, 3*time.Second)
		say("dial own", err)
		if err == nil {
			c.Close()
		}
	}
	for k, port := range map[string]string{"dial other": other, "dial chimera": chimera} {
		c, err := net.DialTimeout("tcp", "127.0.0.1:"+port, 3*time.Second)
		say(k, err)
		if err == nil {
			c.Close()
		}
	}
	l2, err := net.Listen("tcp", "127.0.0.1:0")
	say("listen another", err)
	if err == nil {
		l2.Close()
	}
	c, err := net.DialTimeout("unix", sock, 3*time.Second)
	say("dial unix", err)
	if err == nil {
		c.Close()
	}
	b, _ := json.Marshal(res)
	fmt.Println("PROBE " + string(b))
}

func atoiOr(s string) int { n, _ := strconv.Atoi(s); return n }

// TestLocalPortsSandboxLive runs a program in the real macOS sandbox of the two kinds of Heads that
// talk to servers. A "local-ports" one may serve and reach its own port, and nothing else on this
// computer; a "localhost" one every server here but Chimera's; neither anything beyond it.
func TestLocalPortsSandboxLive(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("the macOS sandbox")
	}
	if _, err := exec.LookPath("sandbox-exec"); err != nil {
		t.Skip("no sandbox-exec")
	}
	serve := func(network, addr string) net.Listener {
		t.Helper()
		l, err := net.Listen(network, addr)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { l.Close() })
		go func() {
			for {
				c, err := l.Accept()
				if err != nil {
					return
				}
				c.Close()
			}
		}()
		return l
	}
	other := serve("tcp", "127.0.0.1:0").Addr().(*net.TCPAddr).Port   // a Mixxer or Blender door, say
	chimera := serve("tcp", "127.0.0.1:0").Addr().(*net.TCPAddr).Port // as if Chimera's interface
	sock := filepath.Join("/tmp", fmt.Sprintf("chimera-test-%d.sock", os.Getpid()))
	os.Remove(sock)
	serve("unix", sock)
	defer os.Remove(sock)
	run := filepath.Join(t.TempDir(), "run")
	os.MkdirAll(run, 0o755)
	// probe tries it all out as a Head that may reach these, on a port of its own. Another program on this Mac may take
	// that port for a moment just then: with six test programs side by side one did (Dec 24 2026).
	probe := func(name string, nw func(own int) pluginNet) (res map[string]string) {
		for try := 1; ; try++ {
			own, err := takeHeadPort(nil)
			if err != nil {
				t.Fatal(err)
			}
			defer releaseHeadPort(own)
			argv, _, ok := macPluginSandbox(os.Args[0], []string{"-test.run=^TestSandboxNetProbe$", "--", "sandbox-net-probe",
				strconv.Itoa(own), strconv.Itoa(other), strconv.Itoa(chimera), sock}, nil, []string{run}, nil, nw(own))
			if !ok {
				t.Skip("no sandbox here")
			}
			out, err := exec.Command(argv[0], argv[1:]...).CombinedOutput()
			i := strings.Index(string(out), "PROBE ")
			if i < 0 {
				t.Fatalf("%s: the probe didn't run (%v):\n%s", name, err, out)
			}
			line := strings.SplitN(string(out[i+6:]), "\n", 2)[0]
			if strings.Contains(line, "address already in use") && try < 4 {
				continue
			}
			if err := json.Unmarshal([]byte(line), &res); err != nil {
				t.Fatalf("%s: %v:\n%s", name, err, out)
			}
			return res
		}
	}
	for _, c := range []struct {
		name string
		nw   func(own int) pluginNet
		want map[string]string
	}{
		{"local-ports", func(own int) pluginNet { return pluginNet{Local: true, Only: []int{own}, Deny: []int{chimera}} }, map[string]string{"listen own": "ok", "dial own": "ok",
			"dial other": "refused", "dial chimera": "refused", "listen another": "refused", "dial unix": "refused",
			"dial away": "refused", "dial away from own": "refused", "send away": "refused"}},
		{"localhost", func(int) pluginNet { return pluginNet{Local: true, Deny: []int{chimera}} }, map[string]string{"listen own": "ok", "dial own": "ok",
			"dial other": "ok", "dial chimera": "refused", "listen another": "ok", "dial unix": "ok",
			"dial away": "refused", "dial away from own": "refused", "send away": "refused"}},
	} {
		res := probe(c.name, c.nw)
		for k, v := range c.want {
			if res[k] != v {
				t.Errorf("%s Head, %s: %q, want %q (all: %v)", c.name, k, res[k], v, res)
			}
		}
	}
}

// A hub older than this build doesn't know which Heads are kept back and may send someone
// else's step for one: the computer refuses it (retryable, so the hub tries elsewhere), and
// still runs its owner's own.
func TestAHeadKeptBackIsRefusedEvenByAnOlderHub(t *testing.T) {
	var mu sync.Mutex
	var failed []failReq
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/fail") {
			var f failReq
			json.NewDecoder(r.Body).Decode(&f)
			mu.Lock()
			failed = append(failed, f)
			mu.Unlock()
		}
		w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()
	no := false
	a := &App{dataDir: t.TempDir(), cfg: Config{Owner: "Alex", DeviceName: "Studio Mac", LendPlugins: true}, quit: make(chan struct{})}
	a.tools = NewToolScanner(a)
	a.tools.plugins = map[string]*installedPlugin{"mixxer": {Manifest: PluginManifest{ID: "mixxer", Lend: &no}, Probe: pluginProbe{Have: true}}}
	n := NewNode(a)
	c := &HubClient{base: srv.URL, token: "t", hc: srv.Client()}
	step := func(requester string) []failReq {
		mu.Lock()
		failed = nil
		mu.Unlock()
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		n.runPluginStep(ctx, cancel, c, &Assignment{StepID: "s1", Kind: "run_plugin", Plugin: "mixxer",
			Input: json.RawMessage(`{"request":"the tempo of Wraith","options":{}}`), Requester: requester}, &runningStep{})
		mu.Lock()
		defer mu.Unlock()
		return append([]failReq{}, failed...)
	}
	got := step("Sam")
	if len(got) != 1 || !got[0].Retryable || !strings.Contains(got[0].Error, "doesn't lend its mixxer Head") {
		t.Fatalf("someone else's step for a Head kept back should be refused, retryable: %+v", got)
	}
	// The owner's own step gets past that (here it fails later: this test has no Python to run the Head).
	if got := step("Alex"); len(got) != 1 || strings.Contains(got[0].Error, "doesn't lend") {
		t.Fatalf("the owner's own step must not be refused for lending: %+v", got)
	}
	// Lent by its owner, it runs for others too.
	a.cfg.HeadLending = map[string]bool{"mixxer": true}
	if got := step("Sam"); len(got) != 1 || strings.Contains(got[0].Error, "doesn't lend") {
		t.Fatalf("a lent Head must run for others: %+v", got)
	}
}
