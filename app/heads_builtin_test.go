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

// fakeMixxer makes a home folder with a Mixxer checkout (its toolkit) and, if built, a
// Mixxer.app in it, and points HOME there; it returns the checkout.
func fakeMixxer(t *testing.T, built bool) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("MIXXER_HOME", "")
	t.Setenv("MIXXER_APP", "")
	mx := filepath.Join(home, "Desktop", "Mixxer")
	files := []string{"agent/toolkit/mixxer", "agent/toolkit/toolkit.py"}
	if built {
		files = append(files, "Mixxer.app/Contents/MacOS/Mixxer")
	}
	for _, f := range files {
		p := filepath.Join(mx, filepath.FromSlash(f))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return mx
}

func TestBuiltinMixxerHeadInstallsWhereMixxerIs(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("Mixxer runs on Macs only")
	}
	fakeMixxer(t, true)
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
	if err := os.WriteFile(filepath.Join(dir, "run.py"), []byte("# an older run.py\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	st := loadHeadsState(data)
	st.Builtins["mixxer"] = headHash(os.DirFS(dir)) // as if Chimera had put that copy there
	b, _ := json.Marshal(st)
	os.WriteFile(headsStatePath(data), b, 0o644)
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

func TestBuiltinMixxerHeadNeedsABuiltMixxer(t *testing.T) {
	fakeMixxer(t, false) // a checkout, but no Mixxer.app
	data := t.TempDir()
	if got := installBuiltinHeads(data); len(got) != 0 {
		t.Fatalf("installed %v without a built Mixxer.app", got)
	}
	t.Setenv("HOME", t.TempDir()) // no Mixxer at all
	if got := installBuiltinHeads(data); len(got) != 0 || fileExists(filepath.Join(data, "plugins", "mixxer")) {
		t.Fatalf("installed %v without Mixxer", got)
	}
	// A Head of the person's own called mixxer is never touched.
	mx := fakeMixxer(t, true)
	own := filepath.Join(data, "plugins", "mixxer")
	os.MkdirAll(own, 0o755)
	os.WriteFile(filepath.Join(own, "plugin.json"), []byte(`{"chimera_plugin":1,"id":"mixxer","entry":"run.py"}`), 0o644)
	if got := installBuiltinHeads(data); len(got) != 0 {
		t.Fatalf("the person's own mixxer Head was replaced: %v", got)
	}
	// MIXXER_HOME names a checkout elsewhere.
	t.Setenv("HOME", t.TempDir())
	t.Setenv("MIXXER_HOME", mx)
	if ok, why := mixxerHere(); runtime.GOOS == "darwin" && !ok {
		t.Fatalf("MIXXER_HOME wasn't used: %s", why)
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
	own := at(`(allow network* (local ip "localhost:50123") (remote ip "localhost:50123"))`)
	ollama := at(`(allow network* (remote ip "localhost:11434"))`)
	never := at(`(deny network* (remote ip "localhost:7470") (local ip "localhost:7470") (remote ip "localhost:7480") (local ip "localhost:7480"))`)
	unix := at("(deny network* (remote unix-socket))")
	if !(deny < own && own < ollama && ollama < never && never < unix) {
		t.Fatalf("later rules win: deny all, allow the ports, then deny Chimera's and Unix sockets:\n%s", p)
	}
	if strings.Contains(p, "localhost:*") || strings.Contains(p, "(allow network* (remote unix-socket))") {
		t.Fatalf("a local-ports Head reaches only its ports:\n%s", p)
	}
	// "localhost" Heads keep every local server and Unix socket, but never Chimera's own ports.
	wide := macPluginSandboxProfile("/usr/bin/python3", nil, []string{t.TempDir()}, nil, pluginNet{Local: true, Deny: []int{7470}})
	if !strings.Contains(wide, `(allow network* (remote ip "localhost:*"))`) || strings.Index(wide, `(allow network* (remote ip "localhost:*"))`) > strings.Index(wide, `(deny network* (remote ip "localhost:7470")`) {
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

// TestLocalPortsSandboxLive runs a program in a "local-ports" Head's real macOS sandbox: it
// may serve and reach its own port, and nothing else on this computer.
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
	own, err := takeHeadPort(nil)
	if err != nil {
		t.Fatal(err)
	}
	defer releaseHeadPort(own)
	run := filepath.Join(t.TempDir(), "run")
	os.MkdirAll(run, 0o755)
	nw := pluginNet{Local: true, Only: []int{own}, Deny: []int{chimera}}
	argv, _, ok := macPluginSandbox(os.Args[0], []string{"-test.run=^TestSandboxNetProbe$", "--", "sandbox-net-probe",
		strconv.Itoa(own), strconv.Itoa(other), strconv.Itoa(chimera), sock}, nil, []string{run}, nil, nw)
	if !ok {
		t.Skip("no sandbox here")
	}
	out, err := exec.Command(argv[0], argv[1:]...).CombinedOutput()
	i := strings.Index(string(out), "PROBE ")
	if i < 0 {
		t.Fatalf("the probe didn't run (%v):\n%s", err, out)
	}
	var res map[string]string
	if err := json.Unmarshal([]byte(strings.SplitN(string(out[i+6:]), "\n", 2)[0]), &res); err != nil {
		t.Fatalf("%v:\n%s", err, out)
	}
	want := map[string]string{"listen own": "ok", "dial own": "ok", "dial other": "refused", "dial chimera": "refused",
		"listen another": "refused", "dial unix": "refused"}
	for k, v := range want {
		if res[k] != v {
			t.Errorf("%s: %q, want %q (all: %v)", k, res[k], v, res)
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
