package main

import (
	"fmt"
	"io"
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
