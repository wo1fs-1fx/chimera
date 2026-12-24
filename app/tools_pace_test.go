package main

import (
	"fmt"
	"io"
	"maps"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// standInProgram is a program that prints words, and adds a line to count each time it's started.
func standInProgram(t *testing.T, p, count, words string) {
	t.Helper()
	script := "#!/bin/sh\necho started >> '" + count + "'\n" + words + "\n"
	if err := os.WriteFile(p, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
}

func TestAProgramIsAskedItsVersionOnlyWhenItChanged(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in is a shell script")
	}
	const patient = time.Minute // a busy Mac's first look at a new program can take more than the 5 s Chimera gives one
	dir := t.TempDir()
	real, link, count := filepath.Join(dir, "python3.14"), filepath.Join(dir, "python3"), filepath.Join(dir, "count")
	standInProgram(t, real, count, "echo Python 3.14.0")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	ask := func() string { return programSays(patient, link, "--version") }
	for range 5 {
		if got := ask(); got != "Python 3.14.0" {
			t.Fatalf("it says %q", got)
		}
	}
	if n := probesIn(count); n != 1 {
		t.Fatalf("asked %d times for one answer", n)
	}
	// Homebrew's way to update it: the link leads to another program.
	newer := filepath.Join(dir, "python3.15")
	standInProgram(t, newer, count, "echo Python 3.15.0")
	if err := os.Remove(link); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(newer, link); err != nil {
		t.Fatal(err)
	}
	if got := ask(); got != "Python 3.15.0" {
		t.Fatalf("after its update it says %q", got)
	}
	if programSays(patient, link, "-3", "--version"); probesIn(count) != 3 {
		t.Fatal("another question took the first one's answer")
	}

	// One that says nothing (slow to start, once) is asked at the next looks too, not for ever.
	quiet, n := filepath.Join(dir, "quiet"), filepath.Join(dir, "quiet-count")
	standInProgram(t, quiet, n, "exit 3")
	for range 6 {
		if got := programSays(patient, quiet, "--version"); got != "" {
			t.Fatalf("it says %q", got)
		}
	}
	if probesIn(n) != 3 {
		t.Fatalf("asked %d times", probesIn(n))
	}
	if programSays(time.Second, filepath.Join(dir, "gone"), "--version") != "" {
		t.Fatal("a program that isn't there said something")
	}

	// One that has said something and is silent once or twice was only slow: its answer stands.
	slow, busy := filepath.Join(dir, "slow"), filepath.Join(dir, "busy")
	standInProgram(t, slow, n, "test -e '"+busy+"' && exit 3; echo Python 3.9.6")
	again := func() string { // ten minutes later
		saidMu.Lock()
		for k, v := range said {
			v.at = v.at.Add(-toolSaysFor)
			said[k] = v
		}
		saidMu.Unlock()
		return programSays(patient, slow, "--version")
	}
	said := []string{again()}
	if err := os.WriteFile(busy, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	for range 4 {
		said = append(said, again())
	}
	if err := os.Remove(busy); err != nil {
		t.Fatal(err)
	}
	said = append(said, again())
	if got := strings.Join(said, "|"); got != "Python 3.9.6|Python 3.9.6|Python 3.9.6|||Python 3.9.6" {
		t.Fatalf("over an hour it said %q", got)
	}
}

// standInComfy answers as ComfyUI does, at one address through its restarts.
type standInComfy struct {
	t     *testing.T
	addr  string
	srv   *httptest.Server
	stats atomic.Int32
	lists atomic.Int32
	nodes atomic.Value // the JSON of /object_info
}

func (c *standInComfy) start() {
	c.t.Helper()
	at := c.addr
	if at == "" {
		at = "127.0.0.1:0"
	}
	var ln net.Listener
	var err error
	for range 50 {
		if ln, err = net.Listen("tcp", at); err == nil {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if err != nil {
		c.t.Fatal(err)
	}
	c.addr = ln.Addr().String()
	c.srv = httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/system_stats":
			c.stats.Add(1)
			io.WriteString(w, `{"system":{"comfyui_version":"0.47.2"},"devices":[]}`)
		case "/object_info":
			c.lists.Add(1)
			io.WriteString(w, c.nodes.Load().(string))
		default:
			http.NotFound(w, r)
		}
	}))
	c.srv.Listener.Close()
	c.srv.Listener = ln
	c.srv.Start()
}

func (c *standInComfy) stop() { c.srv.CloseClientConnections(); c.srv.Close() }

func TestComfyUIListsItsNodesOnlyWhenItIsAnother(t *testing.T) {
	comfy := &standInComfy{t: t}
	comfy.nodes.Store(`{"KSampler":{},"SaveImage":{}}`)
	comfy.start()
	defer func() { comfy.stop() }()
	seen := comfySeen{base: "http://" + comfy.addr}
	look := func(what string, here, came bool, note string, lists int32) {
		t.Helper()
		info, h, c := seen.look()
		if h != here || c != came || h && info.Note != note || comfy.lists.Load() != lists {
			t.Fatalf("%s: here %v, came %v, %q, %d lists; want %v, %v, %q, %d", what, h, c, info.Note, comfy.lists.Load(), here, came, note, lists)
		}
	}
	look("the first look", true, true, "images", 1)
	look("a minute later", true, false, "images", 1)
	look("another", true, false, "images", 1)
	seen.listedAt = seen.listedAt.Add(-comfyListFor)
	look("after ten minutes", true, false, "images", 2)

	// Started again with a pack of nodes for 3D, all between two looks.
	comfy.stop()
	comfy.nodes.Store(`{"KSampler":{},"SaveImage":{},"Hy3DHunyuan3DLoader":{}}`)
	comfy.start()
	look("after it started again", true, true, "images, 3D", 3)
	look("and at the next look", true, false, "images, 3D", 3)

	comfy.stop()
	look("while it's away", false, false, "", 3)
	comfy.start()
	look("when it's back", true, true, "images, 3D", 4)

	// Still starting: it answers, but has no nodes to list yet.
	comfy.stop()
	comfy.nodes.Store(`{}`)
	comfy.start()
	look("while it starts", true, true, "", 5)
	comfy.nodes.Store(`{"KSampler":{}}`)
	look("once it has", true, true, "images", 6)
}

// A server that closes its line after every answer isn't one that keeps starting again.
func TestAComfyUIThatKeepsNoLineOpenDoesntKeepComing(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Connection", "close")
		io.WriteString(w, `{"KSampler":{}}`)
	}))
	defer srv.Close()
	seen := comfySeen{base: srv.URL}
	for i := range 4 {
		if _, here, came := seen.look(); !here || came != (i == 0) {
			t.Fatalf("look %d: here %v, came %v", i, here, came)
		}
	}
}

// The Heads that couldn't run are asked again when ComfyUI comes, the others not.
func TestAHeadThatNeedsComfyUIIsAskedAgainOnceItAnswers(t *testing.T) {
	if findPython() == "" {
		t.Skip("the stand-in Heads' probes are Python")
	}
	comfy := &standInComfy{t: t}
	comfy.nodes.Store(`{"KSampler":{}}`)
	comfy.start()
	comfy.stop() // its address is known, and it isn't there yet
	srv, up := lateOllama(t)
	up.Store(true)
	a := NewApp(t.TempDir(), 0, 0, srv.URL)
	a.tools.comfy.base = "http://" + comfy.addr
	counts := t.TempDir()
	count := func(id string) string { return filepath.Join(counts, id) }
	needs := strings.ReplaceAll(ollamaHeadRun("http://"+comfy.addr, count("needs-comfy"), "", ""), "/api/tags", "/object_info")
	needs = strings.ReplaceAll(needs, `[m["name"] for m in json.load(r).get("models", [])]`, `list(json.load(r))`)
	writeStandInHead(t, a.dataDir, "needs-comfy", needs)
	writeStandInHead(t, a.dataDir, "steady", plainHeadRun(count("steady"), true))
	probes := func() [2]int { return [2]int{probesIn(count("needs-comfy")), probesIn(count("steady"))} }
	a.ollama.Kick()
	a.tools.scan()
	a.tools.scan()
	if got := probes(); got != [2]int{1, 1} || a.tools.Plugin("needs-comfy").Probe.Have {
		t.Fatalf("without ComfyUI: probes %v, %+v", got, a.tools.Plugin("needs-comfy").Probe)
	}
	comfy.start()
	defer comfy.stop()
	a.tools.scan()
	if got := probes(); got != [2]int{2, 1} || !a.tools.Plugin("needs-comfy").Probe.Have {
		t.Fatalf("once ComfyUI answers: probes %v, %+v", got, a.tools.Plugin("needs-comfy").Probe)
	}
	a.tools.scan()
	if got := probes(); got != [2]int{2, 1} {
		t.Fatalf("a look later: probes %v", got)
	}
}

// A Head that can't run here is asked less and less often while nobody looks, as often as before while
// a window is open, and what it said is logged once.
func TestAHeadThatCantRunIsAskedLessAndLessOften(t *testing.T) {
	if findPython() == "" {
		t.Skip("the stand-in Head's probe is Python")
	}
	a := NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:1")
	a.tools.comfy.base = "http://127.0.0.1:1"
	count := filepath.Join(t.TempDir(), "count")
	writeStandInHead(t, a.dataDir, "no-server", plainHeadRun(count, false))
	var kept []string
	for range 6 {
		a.tools.mu.Lock()
		if p := a.tools.plugins["no-server"]; p != nil { // its time has passed
			p.probedAt = p.probedAt.Add(-a.tools.probeKept(p))
		}
		a.tools.mu.Unlock()
		a.tools.scan()
		kept = append(kept, a.tools.probeKept(a.tools.Plugin("no-server")).String())
		a.tools.scan() // and before that it isn't asked
	}
	if got := strings.Join(kept, " "); got != "20m0s 40m0s 1h0m0s 1h0m0s 1h0m0s 1h0m0s" || probesIn(count) != 6 {
		t.Errorf("asked again after %s; %d probes", got, probesIn(count))
	}
	ch := a.subscribe()
	if got := a.tools.probeKept(a.tools.Plugin("no-server")); got != pluginProbeEvery {
		t.Errorf("with a window open: after %s", got)
	}
	a.unsubscribe(ch)

	// Its folder changed (it was put right): asked at once, and from the start.
	manifest := filepath.Join(a.dataDir, "plugins", "no-server", "plugin.json")
	soon := time.Now().Add(3 * time.Second)
	if err := os.Chtimes(manifest, soon, soon); err != nil {
		t.Fatal(err)
	}
	a.tools.scan()
	if got := a.tools.probeKept(a.tools.Plugin("no-server")); got != 2*pluginProbeEvery || probesIn(count) != 7 {
		t.Errorf("after a change: again after %s, %d probes", got, probesIn(count))
	}
}

func init() { probeSlow = time.Minute } // a test's look waits for every Head, however busy the computer is

// hangingHeadRun is the run.py of a stand-in Head whose probe hangs, with a program it started, until the file
// allowed is there. Each probe adds its number and that program's to pids.
func hangingHeadRun(pids, allowed string) string {
	return `import json, os, subprocess, sys, time
child = subprocess.Popen([sys.executable, "-c", "import time; time.sleep(600)"])
with open(` + pyText(pids) + `, "a") as f:
    f.write("%d %d\n" % (os.getpid(), child.pid))
while not os.path.exists(` + pyText(allowed) + `):
    time.sleep(0.05)
child.kill()
child.wait()
print(json.dumps({"have": True, "caps": [], "missing": []}))
`
}

// probesThatRun are the processes of the probes in pids that are still there.
func probesThatRun(pids string) (out []string) {
	b, _ := os.ReadFile(pids)
	for _, pid := range strings.Fields(string(b)) {
		if said := runOut(5*time.Second, "ps", "-p", pid, "-o", "command="); strings.Contains(strings.ToLower(said), "python") {
			out = append(out, said)
		}
	}
	return out
}

// A Head whose probe hangs, as one does on a Mac while macOS asks its person whether Chimera may read a folder, holds
// nobody up: the look goes on, and the others are listed at once. It's ended after a while with what it started, says
// so, and is asked again soon, until it answers.
func TestAHeadThatHangsHoldsNobodyUp(t *testing.T) {
	if findPython() == "" {
		t.Skip("the stand-in Heads' probes are Python")
	}
	slow, most, again := probeSlow, probeMost, lateAgain
	probeSlow, probeMost, lateAgain = 300*time.Millisecond, 6*time.Second, time.Hour
	a := NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:1")
	a.tools.comfy.base = "http://127.0.0.1:1"
	dir := t.TempDir()
	count, pids, allowed := filepath.Join(dir, "count"), filepath.Join(dir, "pids"), filepath.Join(dir, "allowed")
	busy := func() int { a.tools.mu.Lock(); defer a.tools.mu.Unlock(); return len(a.tools.asking) }
	waitFor := func(t *testing.T, what string, ok func() bool) { // Pythons take a while to start on a busy computer
		t.Helper()
		for end := time.Now().Add(time.Minute); !ok(); time.Sleep(10 * time.Millisecond) {
			if time.Now().After(end) {
				t.Fatalf("waited a minute for %s", what)
			}
		}
	}
	t.Cleanup(func() {
		a.Quit()
		waitFor(t, "the probes' end", func() bool { return busy() == 0 })
		probeSlow, probeMost, lateAgain = slow, most, again
	})
	stuck, quick := []string{}, []string{}
	for i := range probesAtOnce + 1 { // more than are asked at once, and first in the folder's order
		stuck = append(stuck, fmt.Sprintf("a-hangs-%d", i))
		writeStandInHead(t, a.dataDir, stuck[i], hangingHeadRun(pids, allowed))
	}
	for i := range 3 {
		quick = append(quick, fmt.Sprintf("b-quick-%d", i))
		writeStandInHead(t, a.dataDir, quick[i], plainHeadRun(count, true))
	}
	can := func(ids []string) bool {
		return !slices.ContainsFunc(ids, func(id string) bool { p := a.tools.Plugin(id); return p == nil || !p.Probe.Have || p.Err != "" })
	}
	begun := func() int { b, _ := os.ReadFile(pids); return strings.Count(string(b), "\n") }

	a.tools.scan()
	waitFor(t, "the quick ones", func() bool { return can(quick) })
	if busy() != len(stuck) || a.tools.Plugin(stuck[0]) != nil {
		t.Fatalf("%d hang, and %s is %+v: the look waited", busy(), stuck[0], a.tools.Plugin(stuck[0]))
	}
	a.tools.scan() // another look meanwhile leaves them be, and what it finds stays
	if busy() != len(stuck) || begun() != len(stuck) || probesIn(count) != len(quick) || !can(quick) {
		t.Errorf("a look meanwhile: %d hang, %d probes of them, %d of the others", busy(), begun(), probesIn(count))
	}
	told := a.subscribe()
	waitFor(t, "the end of those that hang", func() bool { return busy() == 0 })
	select {
	case <-told:
	case <-time.After(5 * time.Second):
		t.Error("no window heard of it")
	}
	a.unsubscribe(told)
	for _, id := range stuck {
		p := a.tools.Plugin(id)
		if p == nil || p.Probe.Have || !strings.HasPrefix(p.Err, "it didn't answer within 6 seconds") || strings.Contains(p.Err, "macOS") != (runtime.GOOS == "darwin") {
			t.Fatalf("%s: %+v", id, p)
		}
		if got := a.tools.probeKept(p); got != lateAgain {
			t.Errorf("%s is asked again after %s", id, got)
		}
	}
	if left := probesThatRun(pids); len(left) != 0 {
		t.Errorf("they're ended, but these run: %q", left)
	}

	// Its time hasn't come: nobody is asked. Then it has, and somebody has clicked Allow.
	a.tools.scan()
	if begun() != len(stuck) || busy() != 0 {
		t.Errorf("asked again at once: %d probes", begun())
	}
	if err := os.WriteFile(allowed, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	lateAgain, probeSlow = 0, time.Minute
	a.tools.scan()
	if !can(stuck) || a.tools.probeKept(a.tools.Plugin(stuck[0])) != pluginProbeEvery {
		t.Errorf("after the click: %+v", a.tools.Plugin(stuck[0]))
	}
}

// What a Head may wait for (a Blender, say) can come while it's still being asked: then it's asked once more.
func TestAHeadIsAskedOnceMoreWhenSomethingCameMeanwhile(t *testing.T) {
	if findPython() == "" {
		t.Skip("the stand-in Head's probe is Python")
	}
	slow := probeSlow
	probeSlow = 100 * time.Millisecond
	t.Cleanup(func() { probeSlow = slow })
	a := NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:1")
	a.tools.comfy.base = "http://127.0.0.1:1"
	dir := t.TempDir()
	count, allowed, blender := filepath.Join(dir, "count"), filepath.Join(dir, "allowed"), filepath.Join(dir, "blender")
	writeStandInHead(t, a.dataDir, "needs-blender", `import json, os, time
have = os.path.exists(`+pyText(blender)+`)
with open(`+pyText(count)+`, "a") as f:
    f.write("probe\n")
while not os.path.exists(`+pyText(allowed)+`):
    time.sleep(0.05)
print(json.dumps({"have": have, "caps": [], "missing": [] if have else ["Blender"]}))
`)
	a.tools.refreshPython()
	a.tools.scanPlugins(false)
	waitFor(t, "its probe", func() bool { return probesIn(count) == 1 })
	for _, f := range []string{blender, allowed} {
		if err := os.WriteFile(f, nil, 0o644); err != nil {
			t.Fatal(err)
		}
		if f == blender {
			a.tools.scanPlugins(true) // the look that finds it
		}
	}
	select {
	case <-a.tools.kick:
	case <-time.After(20 * time.Second):
		t.Fatal("nobody looks again")
	}
	if p := a.tools.Plugin("needs-blender"); p == nil || p.Probe.Have {
		t.Fatalf("it was asked before Blender came: %+v", p)
	}
	probeSlow = time.Minute
	a.tools.scanPlugins(false)
	if p := a.tools.Plugin("needs-blender"); p == nil || !p.Probe.Have || probesIn(count) != 2 {
		t.Errorf("after %d probes: %+v", probesIn(count), p)
	}
}

// A Head that's put in place while the others are looked at stays listed, and one that's taken away while it's asked
// doesn't come back.
func TestHeadsThatComeAndGoDuringALook(t *testing.T) {
	if findPython() == "" {
		t.Skip("the stand-in Heads' probes are Python")
	}
	a := NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:1")
	a.tools.comfy.base = "http://127.0.0.1:1"
	dir := t.TempDir()
	count, pids, allowed := filepath.Join(dir, "count"), filepath.Join(dir, "pids"), filepath.Join(dir, "allowed")
	gone := filepath.Join(a.dataDir, "plugins", "goes")
	writeStandInHead(t, a.dataDir, "goes", hangingHeadRun(pids, allowed))
	writeStandInHead(t, a.dataDir, "stays", plainHeadRun(count, true))
	done := make(chan struct{})
	go func() { defer close(done); a.tools.scan() }()
	waitFor(t, "the look", func() bool { return fileExists(pids) && a.tools.Plugin("stays") != nil })
	writeStandInHead(t, a.dataDir, "comes", plainHeadRun(count, true))
	if _, err := a.tools.refreshPlugin(filepath.Join(a.dataDir, "plugins", "comes")); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(gone); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(allowed, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	<-done
	for range 2 {
		if a.tools.Plugin("comes") == nil || a.tools.Plugin("stays") == nil || a.tools.Plugin("goes") != nil {
			t.Fatalf("listed: %v", slices.Sorted(maps.Keys(a.tools.plugins)))
		}
		a.tools.scan()
	}
	if err := os.RemoveAll(filepath.Join(a.dataDir, "plugins", "stays")); err != nil {
		t.Fatal(err)
	}
	if a.tools.scan(); a.tools.Plugin("stays") != nil {
		t.Error("one that's gone is still listed")
	}
}

// A probe that hangs ends with Chimera.
func TestAProbeThatHangsEndsWithChimera(t *testing.T) {
	if findPython() == "" {
		t.Skip("the stand-in Head's probe is Python")
	}
	a := NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:1")
	a.tools.comfy.base = "http://127.0.0.1:1"
	pids := filepath.Join(t.TempDir(), "pids")
	writeStandInHead(t, a.dataDir, "hangs", hangingHeadRun(pids, "/nowhere"))
	done := make(chan struct{})
	go func() { defer close(done); a.tools.scan() }()
	waitFor(t, "its probe", func() bool { return fileExists(pids) })
	a.Quit()
	select {
	case <-done:
	case <-time.After(20 * time.Second):
		t.Fatal("it goes on")
	}
	if p := a.tools.Plugin("hangs"); p == nil || p.late {
		t.Errorf("cut off by quitting isn't late: %+v", p)
	}
	waitFor(t, "the end of its processes", func() bool { return len(probesThatRun(pids)) == 0 })
}

// A look that finds what the last one found starts nothing and tells no window.
func TestALookAtTheToolsAtRestStartsNothing(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("counts what was started as a Mac and Linux tell it")
	}
	a := NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:1")
	a.tools.comfy.base = "http://127.0.0.1:1"
	writeStandInHead(t, a.dataDir, "steady", plainHeadRun(filepath.Join(t.TempDir(), "count"), true))
	for range 4 { // a program too slow to say its version is asked at three looks
		a.tools.scan()
	}
	ch := a.subscribe()
	defer a.unsubscribe(ch)
	started := childrenSoFar(t)
	for range 3 {
		a.tools.scan()
	}
	if now := childrenSoFar(t); now != started {
		t.Errorf("a program was started: %+v, then %+v", started, now)
	}
	select {
	case <-ch:
		t.Error("the page was told of a look that found nothing new")
	default:
	}
}

// How often it looks: every minute while it matters to somebody, else every five; and when the page is
// opened after a longer while, at once.
func TestHowOftenTheToolsAreLookedAt(t *testing.T) {
	a := NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:1")
	if got := a.tools.rest(); got != toolsAlone {
		t.Errorf("nobody looks: %s", got)
	}
	a.node.mu.Lock()
	a.node.lending = true
	a.node.mu.Unlock()
	if got := a.tools.rest(); got != toolsEvery {
		t.Errorf("while lending: %s", got)
	}
	a.node.mu.Lock()
	a.node.lending = false
	a.node.mu.Unlock()
	kicked := func() string {
		defer a.unsubscribe(a.subscribe())
		if got := a.tools.rest(); got != toolsEvery {
			t.Errorf("with a window open: %s", got)
		}
		select {
		case <-a.tools.kick:
			return "at once"
		default:
			return "in its time"
		}
	}
	for ago, want := range map[time.Duration]string{0: "in its time", 30 * time.Second: "in its time", 2 * time.Minute: "at once"} {
		a.tools.mu.Lock()
		a.tools.last = time.Now().Add(-ago)
		a.tools.mu.Unlock()
		if got := kicked(); got != want {
			t.Errorf("a window opened %s after a look: the next %s, want %s", ago, got, want)
		}
	}
	(*ToolScanner)(nil).pageOpened()
}

// The two ways to know whether Apple's tools are there agree.
func TestAppleToolsAreFoundWithoutAskingEachTime(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("a Mac's")
	}
	want := runOut(time.Minute, "xcode-select", "-p") != ""
	for tries := 0; developerTools() != want; tries++ {
		if tries == 20 {
			t.Fatalf("developer tools: want %v", want)
		}
		time.Sleep(time.Second) // a busy Mac's xcode-select may take longer than it's given
		saidMu.Lock()
		clear(said)
		saidMu.Unlock()
	}
	started := childrenSoFar(t)
	for range 3 {
		if developerTools() != want {
			t.Fatal("it changed its mind")
		}
	}
	if childrenSoFar(t) != started {
		t.Error("xcode-select was asked again")
	}
}

// A program that was only slow to start, as when the computer has just come up and is busy with much else, is found
// at a look a few seconds later, not a minute or five after. One that never answers isn't asked again and again.
func TestASlowProgramIsAskedAgainSoon(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell scripts")
	}
	soon := askAgainIn
	askAgainIn = 30 * time.Millisecond
	bin := t.TempDir()
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	asked := filepath.Join(bin, "asked")
	stand := func(answersAt int) { // it says its version from that time on
		_ = os.Remove(asked)
		script := fmt.Sprintf("#!/bin/sh\necho x >> '%s'\nn=$(wc -l < '%s')\n[ $n -ge %d ] && echo 'Blender 5.0.1'\nexit 0\n", asked, asked, answersAt)
		if err := os.WriteFile(filepath.Join(bin, "blender"), []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	times := func() int {
		b, _ := os.ReadFile(asked)
		return strings.Count(string(b), "x")
	}
	looks := func() (*App, func()) {
		a := NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:1")
		a.tools.comfy.base = "http://127.0.0.1:1"
		done := make(chan struct{})
		go func() { a.tools.loop(); close(done) }()
		return a, func() { a.quitOnce.Do(func() { close(a.quit) }); <-done }
	}

	till := func(what string, ok func() bool) { // a busy Mac takes seconds to start a script
		t.Helper()
		for by := time.Now().Add(2 * time.Minute); !ok(); time.Sleep(10 * time.Millisecond) {
			if time.Now().After(by) {
				t.Fatalf("waited two minutes for %s", what)
			}
		}
	}

	end := func() {}
	for try := 1; ; try++ { // (on a Mac this busy its second answer may be too slow as well, and the next look is minutes away)
		stand(2)
		var a *App
		a, end = looks()
		found := func() bool { return blenderOf(a) == "Blender 5.0.1" }
		for by := time.Now().Add(20 * time.Second); !found() && time.Now().Before(by); {
			time.Sleep(10 * time.Millisecond)
		}
		ok := found()
		end()
		if n := times(); ok && n != 2 {
			t.Errorf("asked %d times", n)
		}
		if ok {
			break
		}
		if try == 4 {
			t.Fatal("the slow Blender isn't found")
		}
	}

	stand(1000)
	_, end = looks()
	till("three looks", func() bool { return times() >= 3 })
	time.Sleep(20 * askAgainIn)
	end()
	if n := times(); n != 3 {
		t.Errorf("one that never answers was asked %d times", n)
	}
	askAgainIn = soon // (the looks have ended)
}

func blenderOf(a *App) string {
	a.tools.mu.Lock()
	defer a.tools.mu.Unlock()
	return a.tools.ext["blender"].Version
}

// An app opened from the Dock has no language set, and ps then spelled out what isn't English in a path.
func TestProgramsAreFoundWhateverTheirLetters(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("elsewhere ps gives a program's name alone")
	}
	for _, v := range []string{"LANG", "LC_ALL", "LC_CTYPE"} {
		t.Setenv(v, "")
	}
	dir := filepath.Join(realDir(t.TempDir()), "Zoë 作品.app")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, "sleeper")
	if err := os.Symlink("/bin/sleep", p); err != nil { // (a Mac ends a copy of a program of its own)
		t.Fatal(err)
	}
	cmd := exec.Command(p, "60")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cmd.Process.Kill(); _ = cmd.Wait() }()
	plain := func(p string) string { return strings.TrimPrefix(p, "/private") }
	waitFor(t, "it among the running programs", func() bool {
		return slices.ContainsFunc(runningPrograms(), func(l string) bool { return plain(strings.TrimSpace(l)) == plain(p) })
	})
	if !slices.Contains(programsIn(dir), cmd.Process.Pid) {
		t.Errorf("not among the programs of its app: %v", programsIn(dir))
	}
}
