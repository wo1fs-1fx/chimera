package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// modelStore is a folder of models in the making.
type modelStore struct {
	t   *testing.T
	dir string
}

func newModelStore(t *testing.T) modelStore {
	s := modelStore{t, filepath.Join(t.TempDir(), "models")}
	_ = os.MkdirAll(filepath.Join(s.dir, "blobs"), 0o755)
	return s
}

// blob puts a file in, a day old, and gives its digest.
func (s modelStore) blob(text string) string {
	sum := hexSum([]byte(text))
	p := filepath.Join(s.dir, "blobs", "sha256-"+sum)
	_ = os.WriteFile(p, []byte(text), 0o644)
	old := time.Now().Add(-24 * time.Hour)
	_ = os.Chtimes(p, old, old)
	return "sha256:" + sum
}

func (s modelStore) put(path, text string) {
	p := filepath.Join(s.dir, filepath.FromSlash(path))
	_ = os.MkdirAll(filepath.Dir(p), 0o755)
	if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
		s.t.Fatal(err)
	}
}

// link writes a model down as Ollama has since 0.40.0: a link to the manifest, a file of the store itself.
func (s modelStore) link(name, manifest string) (digest string) {
	digest = s.blob(manifest)
	p := filepath.Join(s.dir, "manifests-v2", filepath.FromSlash(name))
	_ = os.MkdirAll(filepath.Dir(p), 0o755)
	if err := os.Symlink("../../../../blobs/"+strings.Replace(digest, ":", "-", 1), p); err != nil {
		s.t.Fatal(err)
	}
	return digest
}

// manifestOf is a manifest as Ollama writes it: a config and layers, each a file of the store.
func manifestOf(digests ...string) string {
	const head = `{"schemaVersion":2,"mediaType":"application/vnd.docker.distribution.manifest.v2+json"`
	var ls []string
	for i, d := range digests {
		ls = append(ls, fmt.Sprintf(`{"mediaType":"application/vnd.ollama.image.model","digest":"%s","size":%d}`, d, 40000000000000001+i))
	}
	return head + `,"config":` + ls[0] + `,"layers":[` + strings.Join(ls[1:], ",") + `]}`
}

// olderTidies is what an Ollama from before 0.40.0 does as it starts: it reads manifests alone, and deletes every file
// that isn't named there. It says which.
func (s modelStore) olderTidies() (gone []string) {
	named := map[string]bool{}
	files, _ := filepath.Glob(filepath.Join(s.dir, "manifests", "*", "*", "*", "*"))
	for _, f := range files {
		var m struct {
			Config struct{ Digest string }
			Layers []struct{ Digest string }
		}
		b, _ := os.ReadFile(f)
		if err := json.Unmarshal(b, &m); err != nil {
			s.t.Fatalf("an older Ollama can't read %s: %v", f, err)
		}
		named[m.Config.Digest] = true
		for _, l := range m.Layers {
			named[l.Digest] = true
		}
	}
	blobs, _ := os.ReadDir(filepath.Join(s.dir, "blobs"))
	for _, b := range blobs {
		if !named[strings.Replace(b.Name(), "-", ":", 1)] {
			gone = append(gone, b.Name())
		}
	}
	return gone
}

// Ollama tidies its folder of models as it starts. Chimera's own leaves that out where a newer one's models would go,
// or a download somebody may still go on with, and only there: what's left over is to go some day.
func TestAStoreIsTidiedUnlessSomethingWouldBeLost(t *testing.T) {
	s, now := newModelStore(t), time.Now()
	tidy := func(what string) {
		t.Helper()
		if why := whyNotTidy(s.dir, now); why != "" {
			t.Errorf("%s: %s", what, why)
		}
	}
	kept := func(what, words string) {
		t.Helper()
		if why := whyNotTidy(s.dir, now); !strings.Contains(why, words) {
			t.Errorf("%s: %q", what, why)
		}
	}
	if why := whyNotTidy(filepath.Join(s.dir, "nowhere"), now); why != "" {
		t.Error("no store at all is in danger:", why)
	}
	s.put("manifests/registry.ollama.ai/library/old/1b", manifestOf(s.blob("config 1"), s.blob("weights 1")))
	s.link("ollama.com/library/new/4b", manifestOf(s.blob("config 2"), s.blob("weights 2")))
	child := s.blob(manifestOf(s.blob("config 3"), s.blob("weights 3")))
	s.link("ollama.com/library/list/8b", `{"schemaVersion":2,"mediaType":"application/vnd.ollama.manifest.list.v2+json","manifests":[{"digest":"`+child+`","runner":"ggml"}]}`)
	tidy("what Ollama 0.40.21 can read")

	// A download that was broken off: Ollama gets the small files first, whole, and no model names them.
	s.blob("the config of a model that never came")
	part := filepath.Join(s.dir, "blobs", "sha256-"+strings.Repeat("a", 64)+"-partial-0")
	_ = os.WriteFile(part, []byte("part of a download"), 0o644)
	kept("a download of today", "broken off")
	if !pullUnderWay(s.dir, now) || pullUnderWay(s.dir, now.Add(2*time.Minute)) {
		t.Error("a download that's under way, and one that isn't")
	}
	old := now.Add(-8 * 24 * time.Hour)
	_ = os.Chtimes(part, old, old)
	tidy("a download nobody has gone on with for a week")

	third := s.blob(manifestOf(s.blob("config 4"), s.blob("weights 4")))
	s.put("manifests-v2/ollama.com/library/later/2b", `{"config":{"digest":"`+s.blob("config 5")+`"},"parts":["`+third+`"]}`)
	kept("a model written down in another way", "another way")
	_ = os.Remove(filepath.Join(s.dir, "manifests-v2/ollama.com/library/later/2b"))
	tidy("without it")
	list := s.blob(`{"config":{"digest":"` + s.blob("config 6") + `"},"weights":"` + third + `"}`)
	s.link("ollama.com/library/later/3b", `{"manifests":[{"digest":"`+list+`"}]}`)
	kept("one in a list of them", "another way")
	_ = os.Remove(filepath.Join(s.dir, "manifests-v2/ollama.com/library/later/3b"))
	s.put("manifests-v3/ollama.com/library/later/70b", manifestOf(s.blob("config 7"), s.blob("weights 7")))
	kept("a folder of a newer one's", "manifests-v3")

	// So it's started without the tidying, with the folder of models that was chosen.
	o := newOwnOllamaApp(t)
	o.packed(t, "99.0.1", nil)
	t.Setenv("OLLAMA_MODELS", s.dir)
	o.ollama.check()
	if err := o.ollama.wake(context.Background()); err != nil {
		t.Fatal(err)
	}
	if env := o.env(t); env["OLLAMA_NOPRUNE"] != "1" || env["OLLAMA_MODELS"] != s.dir {
		t.Errorf("started with %q and %q", env["OLLAMA_NOPRUNE"], env["OLLAMA_MODELS"])
	}
	o.b.stop()
	_ = os.RemoveAll(filepath.Join(s.dir, "manifests-v3"))
	n := o.again(t)
	n.ollama.check()
	if err := n.ollama.wake(context.Background()); err != nil {
		t.Fatal(err)
	}
	if env := n.env(t); env["OLLAMA_NOPRUNE"] != "" {
		t.Errorf("a store it can tidy is started with %q", env["OLLAMA_NOPRUNE"])
	}
}

// An Ollama from before 0.40.0 knows only of the models in manifests, and deletes the files of all others as it starts.
// Ollama writes the ones it downloads down there too, and Chimera those that were made on the computer.
func TestAnOlderOllamaKeepsTheModelsMadeHere(t *testing.T) {
	s := newModelStore(t)
	pulled := manifestOf(s.blob("config 1"), s.blob("weights 1"))
	was := `{"config":{"digest":"` + s.blob("config 1") + `"},"layers":[{"digest":"` + s.blob("weights 1") + `"},{"digest":"` + s.link("ollama.com/library/pulled/1b", pulled) + `"}]}`
	s.put("manifests/registry.ollama.ai/library/pulled/1b", was)
	s.link("ollama.com/library/hydra/1.0", manifestOf(s.blob("config 2"), s.blob("weights 2")))
	s.link("ollama.com/alex/mine/latest", manifestOf(s.blob("config 3"), s.blob("weights 3"), s.blob("a template")))
	s.link("models.example.com%3A5000/alex/far/q8", manifestOf(s.blob("config 4"), s.blob("weights 4")))
	if gone := s.olderTidies(); len(gone) != 10 {
		t.Fatalf("an older one would have deleted %d files: %v", len(gone), gone)
	}
	if n := keepForOlder(s.dir); n != 3 {
		t.Errorf("%d were written down", n)
	}
	if gone := s.olderTidies(); len(gone) != 0 {
		t.Errorf("an older one deletes %v", gone)
	}
	if b, _ := os.ReadFile(filepath.Join(s.dir, "manifests/registry.ollama.ai/library/pulled/1b")); string(b) != was {
		t.Errorf("Ollama's own copy was changed: %s", b)
	}
	b, err := os.ReadFile(filepath.Join(s.dir, "manifests/registry.ollama.ai/alex/mine/latest"))
	if err != nil || !strings.Contains(string(b), `"size":40000000000000001`) || strings.Count(string(b), `"digest"`) != 4 {
		t.Errorf("%v: %s", err, b)
	}
	if !fileExists(filepath.Join(s.dir, "manifests", "models.example.com:5000", "alex", "far", "q8")) {
		t.Error("one from another place isn't where an older one looks")
	}
	if n := keepForOlder(s.dir); n != 0 {
		t.Errorf("%d were written again", n)
	}
	if why := whyNotTidy(s.dir, time.Now()); why != "" {
		t.Errorf("Chimera's own can't read them now: %s", why)
	}
	for _, bad := range []string{"", "x", "{}", `{"mediaType":"application/vnd.ollama.manifest.list.v2+json","manifests":[]}`, strings.Replace(pulled, `"layers":[`, `"layers":[],"was":[`, 1)} {
		if out, ok := olderManifest(s.dir, []byte(bad)); ok {
			t.Errorf("%q is written down as %s", bad, out)
		}
	}

	// One that comes for several programs, copied (ollama cp) and then removed under its own name: two of its three are here.
	one, two := s.blob(manifestOf(s.blob("config 6"), s.blob("weights 6"))), s.blob(manifestOf(s.blob("config 7"), s.blob("weights 7")))
	s.link("ollama.com/library/copied/4b", `{"schemaVersion":2,"mediaType":"application/vnd.ollama.manifest.list.v2+json","manifests":[{"digest":"sha256:`+strings.Repeat("0", 64)+`"},{"digest":"`+one+`","runner":"ggml"},{"digest":"`+two+`","runner":"mlx"}]}`)
	if n, gone := keepForOlder(s.dir), s.olderTidies(); n != 1 || len(gone) != 0 {
		t.Errorf("a copied one: %d written down, an older one deletes %v", n, gone)
	}
	b, _ = os.ReadFile(filepath.Join(s.dir, "manifests/registry.ollama.ai/library/copied/4b"))
	if !strings.Contains(string(b), `"config":{"digest":"`+s.blob("config 6")) || strings.Count(string(b), "ollama.image.model") != 2 {
		t.Errorf("an older one is told of another model than the first, or more than that one's config and weights: %s", b)
	}

	// Chimera sees to it while its own runs, and once more before that goes.
	at := func(name string) string {
		return filepath.Join(s.dir, "manifests", "registry.ollama.ai", filepath.FromSlash(name))
	}
	_ = os.Remove(at("library/hydra/1.0"))
	o := newOwnOllamaApp(t)
	o.packed(t, "99.0.1", nil)
	t.Setenv("OLLAMA_MODELS", s.dir)
	go o.ollama.loop()
	longWait(t, "Chimera's own Ollama", o.ours)
	longWait(t, "the model to be written down", func() bool { return fileExists(at("library/hydra/1.0")) })
	s.link("ollama.com/library/another/1b", manifestOf(s.blob("config 5"), s.blob("weights 5")))
	o.Quit()
	o.b.stop()
	if !fileExists(at("library/another/1b")) {
		t.Error("one made just before Chimera is quit")
	}
}

// macOS holds whoever opens a folder on an external drive until its question is answered, and that may be tomorrow:
// Ollama is started all the same, and Chimera can be quit.
func TestADriveThatDoesntAnswerHoldsUpNothing(t *testing.T) {
	o := newOwnOllamaApp(t)
	o.packed(t, "99.0.1", nil)
	answered, asked := make(chan struct{}), make(chan struct{}, 20)
	free := sync.OnceFunc(func() { close(answered) })
	old, look := ownStoreWait, lookAtStore
	t.Cleanup(func() {
		free()
		for len(asked) > 0 { // nobody waits for those that look: they're past asking who does it
			<-asked
		}
		ownStoreWait, lookAtStore = old, look
	})
	lookAtStore = func(string, time.Time) string { asked <- struct{}{}; <-answered; return "" }
	ownStoreWait = 300 * time.Millisecond
	o.ollama.check()
	began := time.Now()
	if err := o.ollama.wake(context.Background()); err != nil {
		t.Fatal(err)
	}
	if env := o.env(t); env["OLLAMA_NOPRUNE"] != "1" {
		t.Errorf("it may tidy a folder nobody could look into: %q", env["OLLAMA_NOPRUNE"])
	}
	t.Logf("started after %s", time.Since(began).Round(time.Millisecond))

	// Quit while a start waits for the drive.
	n := o.again(t)
	ownStoreWait, ownStopWait = time.Hour, time.Second
	n.ollama.check()
	n.b.begin(false)
	time.Sleep(400 * time.Millisecond)
	began = time.Now()
	n.Quit()
	n.b.stop()
	if took := time.Since(began); took > 10*time.Second {
		t.Errorf("Chimera took %s to quit", took)
	}
	starts := n.starts()
	free()
	time.Sleep(300 * time.Millisecond)
	if n.starts() != starts {
		t.Error("the drive answers, and Ollama is started though Chimera has quit")
	}
}

// Ollama's installer on Linux makes a service that starts with the computer, runs as another user and has models of its
// own. Chimera leaves it its port.
func TestOllamasServiceOnLinuxKeepsItsPlace(t *testing.T) {
	type unit struct {
		at     string
		starts bool
	}
	var now atomic.Value
	now.Store(unit{"active", true})
	oldUnit, oldFresh := ollamaUnit, ownUnitFresh
	t.Cleanup(func() { ollamaUnit, ownUnitFresh = oldUnit, oldFresh })
	standIn := func(t *testing.T) *ownOllamaApp {
		o := newOwnOllamaApp(t)
		o.b.system = "linux-amd64"
		script := filepath.Join(t.TempDir(), "ollama")
		_ = os.WriteFile(script, []byte(fakeOllamaScript(t)), 0o755)
		o.b.anyInstalled = func() bool { return true }
		o.b.installed = func() (ollamaRuntime, bool) {
			return ollamaRuntime{Version: "0.12.3", Dir: filepath.Dir(script), Exe: script}, true
		}
		ownUnitFresh, ownAppWait = 0, 2*time.Second
		ollamaUnit = func() (string, bool) { u := now.Load().(unit); return u.at, u.starts }
		ollamaAppRuns = func() bool {
			at := now.Load().(unit).at
			return at == "activating" || at == "deactivating" || at == "active"
		}
		return o
	}
	look := func(o *ownOllamaApp) (starting bool) {
		o.ollama.check()
		o.b.tend()
		o.b.mu.Lock()
		defer o.b.mu.Unlock()
		return o.b.turn != nil || o.b.proc != nil
	}

	t.Run("stopped by its person", func(t *testing.T) {
		o := standIn(t)
		now.Store(unit{"inactive", true})
		for i := 0; i < 5; i++ {
			if look(o) {
				t.Fatal("one with other models is started in its place")
			}
			time.Sleep(20 * time.Millisecond)
		}
		if st := o.ollama.State(); st.Status != "stopped" || !st.CanStart || st.Error != "" {
			t.Errorf("the page is told %+v", st)
		}
		if err := o.ollama.wake(context.Background()); err != nil || !o.ours() {
			t.Fatalf("a chat that needs one: %v", err)
		}
		// The service is started again, and refused its port every few seconds.
		now.Store(unit{"activating", true})
		ollamaUse.last.Store(time.Now().Add(-time.Hour).UnixNano())
		look(o)
		if o.b.runs() {
			t.Fatal("it never gets its port back")
		}
		ln, err := net.Listen("tcp", "127.0.0.1:"+o.port)
		if err != nil {
			t.Fatal(err)
		}
		srv := &http.Server{Handler: fakeOllamaAnswers("0.50.0", "theirs:8b")}
		go srv.Serve(ln)
		defer srv.Close()
		now.Store(unit{"active", true})
		look(o)
		if !o.running() || o.ours() {
			t.Errorf("%+v", o.ollama.State())
		}
	})
	t.Run("switched off for good", func(t *testing.T) {
		o := standIn(t)
		now.Store(unit{"inactive", false})
		look(o)
		time.Sleep(20 * time.Millisecond)
		look(o)
		longWait(t, "Chimera's", func() bool { o.ollama.check(); return o.ours() })
	})
	t.Run("restarted", func(t *testing.T) { // Connect, or a chat, in just that moment
		o := standIn(t)
		now.Store(unit{"deactivating", true})
		look(o)
		got := inBackground(func() error { return o.ollama.wake(context.Background()) })
		time.Sleep(300 * time.Millisecond)
		if o.starts() != 0 {
			t.Fatal("its place was taken")
		}
		ln, err := net.Listen("tcp", "127.0.0.1:"+o.port)
		if err != nil {
			t.Fatal(err)
		}
		srv := &http.Server{Handler: fakeOllamaAnswers("0.50.0", "theirs:8b")}
		go srv.Serve(ln)
		defer srv.Close()
		if err := <-got; err != nil || o.ours() || o.starts() != 0 {
			t.Errorf("%v, %d started", err, o.starts())
		}
	})
	if at, starts := oldUnit(); runtime.GOOS != "linux" && (at != "" || starts) {
		t.Errorf("another system has %q", at)
	}
}

func inBackground[T any](f func() T) chan T {
	c := make(chan T, 1)
	go func() { c <- f() }()
	return c
}

// What launchctl says of Homebrew's Ollama on a Mac, which is given its place as the service on Linux is.
func TestHomebrewsServiceIsRead(t *testing.T) {
	const runs = `{
	"LimitLoadToSessionType" = "Aqua";
	"Label" = "homebrew.mxcl.ollama";
	"OnDemand" = false;
	"LastExitStatus" = 256;
	"PID" = 539;
	"Program" = "/opt/homebrew/opt/ollama/bin/ollama";
};`
	for list, want := range map[string]string{
		runs: "active",
		strings.Replace(runs, "\t\"PID\" = 539;\n", "", 1): "activating",
		"": "",
		"Could not find service \"homebrew.mxcl.ollama\" in domain for port": "",
	} {
		if got := brewServiceAt(list); got != want {
			t.Errorf("%q, want %q, of\n%s", got, want, list)
		}
	}
}

// An Ollama in Docker is seen only while it answers: when it's away for a moment, Chimera doesn't download one of its
// own in its place, which would have the port at the next start of the computer.
func TestAnOllamaInDockerIsntReplaced(t *testing.T) {
	old := ownTheirsFor
	t.Cleanup(func() { ownTheirsFor = old })
	ownTheirsFor = 200 * time.Millisecond
	o := newOwnOllamaApp(t)
	gh := o.release(t, "linux-amd64")
	gh.hold = make(chan struct{})
	defer close(gh.hold)
	theirs := func() *http.Server {
		ln, err := net.Listen("tcp", "127.0.0.1:"+o.port)
		if err != nil {
			t.Fatal(err)
		}
		srv := &http.Server{Handler: fakeOllamaAnswers("0.50.0", "theirs:8b")}
		go srv.Serve(ln)
		return srv
	}
	// Chimera is up before it, the first time ever.
	go o.ollama.loop()
	longWait(t, "a download to begin", func() bool { g := o.ollama.State().Getting; return g != nil && g.Done > 0 })
	srv := theirs()
	o.ollama.Kick()
	longWait(t, "theirs to be used", o.running)
	longWait(t, "the download to end", func() bool {
		o.b.mu.Lock()
		defer o.b.mu.Unlock()
		return o.b.turn == nil
	})
	if o.b.declined() {
		t.Error("nobody stopped it")
	}
	longWait(t, "it to be noted", func() bool { o.ollama.Kick(); return fileExists(o.b.theirsFile()) })
	asked := len(gh.ranges())

	srv.Close() // docker restart
	for i := 0; i < 8; i++ {
		o.ollama.Kick()
		time.Sleep(50 * time.Millisecond)
	}
	longWait(t, "the page to say so", func() bool { return o.ollama.State().Status == "missing" })
	if st := o.ollama.State(); st.GetBytes != int64(len(gh.file)) || st.Getting != nil || st.CanStart {
		t.Errorf("the page is told %+v", st)
	}
	if err := o.ollama.wake(context.Background()); err == nil || !strings.HasPrefix(err.Error(), "The Ollama that Chimera uses on this computer doesn't answer") {
		t.Errorf("a chat is told %v", err)
	}
	if n := len(gh.ranges()); n != asked {
		t.Fatalf("it's downloaded all the same (%d requests)", n-asked)
	}
	// Chimera opened again knows it still, and the button gets one all the same.
	n := o.again(t)
	n.b.anyInstalled = func() bool { return false }
	n.ollama.check()
	n.b.tend()
	n.ollama.check()
	n.b.tend()
	if n.ollama.State().Status != "missing" {
		t.Errorf("after a restart: %+v", n.ollama.State())
	}
	n.b.begin(true)
	longWait(t, "the download", func() bool { return len(gh.ranges()) > asked })
	if fileExists(n.b.theirsFile()) {
		t.Error("asked for by hand, it's still left to theirs")
	}
}

// Before Chimera's own goes for Ollama's own app, programs that aren't Chimera's get some time to finish with it.
func TestOthersFinishBeforeItGivesWay(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("the app's folder is a Mac's here")
	}
	o := newOwnOllamaApp(t)
	store := newModelStore(t)
	t.Setenv("OLLAMA_MODELS", store.dir)
	o.packed(t, "99.0.1", nil)
	oldClients, oldWait := portClients, ownOthersWait
	t.Cleanup(func() { portClients, ownOthersWait = oldClients, oldWait })
	o.ollama.check()
	if err := o.ollama.wake(context.Background()); err != nil {
		t.Fatal(err)
	}
	server, _ := o.lastPID(t)
	if n := portClients(o.port, server); n != 0 { // Chimera's own connections are open still
		t.Errorf("%d others", n)
	}
	cmd := exec.Command("/usr/bin/curl", "-sN", "http://127.0.0.1:"+o.port+"/api/chat", "-d", `{"messages":[{"content":"slowly"}]}`)
	out, _ := cmd.StdoutPipe()
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	first := make([]byte, 10)
	_, _ = io.ReadFull(out, first)
	if n := portClients(o.port, server); n != 1 {
		t.Errorf("%d others while curl is at it", n)
	}
	// The app is at the door.
	pid := filepath.Join(os.Getenv("HOME"), "Library", "Application Support", "Ollama", "ollama.pid")
	_ = os.MkdirAll(filepath.Dir(pid), 0o755)
	door := func() (still bool) {
		_ = os.WriteFile(pid, []byte("99999999"), 0o644)
		ollamaUse.last.Store(time.Now().Add(-time.Hour).UnixNano())
		o.b.tend()
		return o.b.runs()
	}
	if !door() {
		t.Fatal("curl was cut off")
	}
	rest, _ := io.ReadAll(out)
	if err := cmd.Wait(); err != nil || !strings.Contains(string(rest), `"done":true`) {
		t.Errorf("curl got %v: %s", err, rest)
	}
	// A download may take as long as it takes, anything else that long at most.
	portClients = func(string, int) int { return 1 }
	ownOthersWait = 0
	part := filepath.Join(store.dir, "blobs", "sha256-"+strings.Repeat("a", 64)+"-partial")
	_ = os.WriteFile(part, []byte("x"), 0o644)
	if !door() {
		t.Fatal("a download was cut off")
	}
	old := time.Now().Add(-time.Hour)
	_ = os.Chtimes(part, old, old)
	if door() {
		t.Error("an open connection that nobody uses keeps the app out for good")
	}
}

func TestReadingWhoIsConnected(t *testing.T) {
	const lsof = "p100\nf12\nn127.0.0.1:11434->127.0.0.1:50001\nf13\nn127.0.0.1:11434->127.0.0.1:50002\nf14\nn127.0.0.1:61000->127.0.0.1:61001\np200\nf7\nn127.0.0.1:50001->127.0.0.1:11434\nf8\nn127.0.0.1:7470->127.0.0.1:50009\n"
	const netstat = "\r\nAktive Verbindungen\r\n\r\n  Proto  Lokale Adresse         Remoteadresse          Status           PID\r\n  TCP    127.0.0.1:11434        0.0.0.0:0              ABHÖREN          100\r\n  TCP    127.0.0.1:11434        127.0.0.1:50001        HERGESTELLT      100\r\n  TCP    127.0.0.1:11434        127.0.0.1:50002        HERGESTELLT      100\r\n  TCP    127.0.0.1:50001        127.0.0.1:11434        HERGESTELLT      200\r\n  TCP    127.0.0.1:50002        127.0.0.1:11434        HERGESTELLT      300\r\n"
	const proc = "  sl  local_address rem_address   st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode\n" +
		"   0: 0100007F:2CAA 00000000:0000 0A 00000000:00000000 00:00000000 00000000  1000        0 900 1 0000 100 0 0 10 0\n" +
		"   1: 0100007F:2CAA 0100007F:C351 01 00000000:00000000 00:00000000 00000000  1000        0 901 1 0000 20 4 30 10 -1\n" +
		"   2: 0100007F:2CAA 0100007F:C352 01 00000000:00000000 00:00000000 00000000  1000        0 902 1 0000 20 4 30 10 -1\n" +
		"   3: 0100007F:C351 0100007F:2CAA 01 00000000:00000000 00:00000000 00000000  1000        0 903 1 0000 20 4 30 10 -1\n" +
		"   4: 0100007F:C352 0100007F:2CAA 01 00000000:00000000 00:00000000 00000000  1000        0 904 1 0000 20 4 30 10 -1\n"
	for name, read := range map[string]func() (all, own map[string]bool){
		"lsof":    func() (all, own map[string]bool) { return lsofPairs(lsof, "11434", 100) },
		"netstat": func() (all, own map[string]bool) { return netstatPairs(netstat, "11434", 100, 200) },
		"proc":    func() (all, own map[string]bool) { return procNetPairs(proc, "11434", map[string]bool{"903": true}) },
	} {
		all, own := read()
		if len(all) != 2 || len(own) != 1 {
			t.Errorf("%s: %v, %v", name, all, own)
		}
		for from := range own {
			if !all[from] {
				t.Errorf("%s: %s isn't one of them", name, from)
			}
		}
	}
}

// Ollama's own opens its port at once and answers only when it has seen to the graphics chip: that's not another
// program with its port. And what fails without being the program's fault isn't held against it.
func TestOllamasOwnIsWaitedForWhileItStarts(t *testing.T) {
	o := newOwnOllamaApp(t)
	o.packed(t, "99.0.1", nil)
	var opening atomic.Bool
	opening.Store(true)
	ollamaAppRuns = opening.Load
	ownAppWait = 0 // it has been at it for a while
	ownSecondLook = 20 * time.Millisecond
	ln, err := net.Listen("tcp", "127.0.0.1:"+o.port)
	if err != nil {
		t.Fatal(err)
	}
	var ready atomic.Bool
	answers := fakeOllamaAnswers("0.50.0", "theirs:8b")
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !ready.Load() {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		answers.ServeHTTP(w, r)
	})}
	go srv.Serve(ln)
	got := inBackground(func() error { return o.ollama.wake(context.Background()) })
	select {
	case err := <-got:
		t.Fatalf("it wasn't waited for: %v", err)
	case <-time.After(1500 * time.Millisecond):
	}
	ready.Store(true)
	if err := <-got; err != nil || o.ours() {
		t.Fatalf("%v, %+v", err, o.ollama.State())
	}

	// Another program with the port, while a newer Ollama is installed: that one is still the one to start.
	ready.Store(false)
	opening.Store(false)
	script := filepath.Join(t.TempDir(), "ollama")
	_ = os.WriteFile(script, []byte(fakeOllamaScript(t)), 0o755)
	o.b.installed = func() (ollamaRuntime, bool) {
		return ollamaRuntime{Version: "99.0.2", Dir: filepath.Dir(script), Exe: script}, true
	}
	o.ollama.check()
	if err := o.ollama.wake(context.Background()); err == nil || !strings.Contains(err.Error(), "another program") {
		t.Fatalf("%v", err)
	}
	srv.Close()
	o.ollama.check()
	if err := o.ollama.wake(context.Background()); err != nil {
		t.Fatal(err)
	}
	if env := o.env(t); realDir(env["CWD"]) != realDir(filepath.Dir(script)) {
		t.Errorf("an older one was started: %s", env["CWD"])
	}
}

// A backup that was put back may have dropped what makes a file a program.
func TestAnOllamaThatIsntAProgramAnyMoreIsUnpackedAgain(t *testing.T) {
	o := newOwnOllamaApp(t)
	o.packed(t, "99.0.1", nil)
	o.ollama.check()
	if err := o.ollama.wake(context.Background()); err != nil {
		t.Fatal(err)
	}
	p, _ := o.lastPID(t)
	interruptProgram(p)
	gone(t, "the server", p)
	waitFor(t, "its end to be noted", func() bool { return !o.b.runs() })
	for _, f := range []string{ollamaExeName, "llama-server"} {
		_ = os.Chmod(filepath.Join(o.dataDir, "ollama", "99.0.1", f), 0o644)
	}
	o.b.mu.Lock()
	o.b.doubt = false // as after Chimera is opened again
	o.b.mu.Unlock()
	o.ollama.check()
	if o.ollama.wake(context.Background()) == nil {
		t.Fatal("the stand-in can't have started")
	}
	if err := o.ollama.wake(context.Background()); err != nil || !o.ours() {
		t.Fatalf("it's never made whole: %v", err)
	}
}

// On Linux it's downloaded again then: nothing here says which of its files were programs.
func TestAnOllamaThatIsntAProgramAnyMoreIsDownloadedAgain(t *testing.T) {
	o := newOwnOllamaApp(t)
	gh := o.release(t, "linux-amd64")
	if err := o.ollama.Start(time.Second, true); err != nil && !errors.As(err, new(stillGetting)) {
		t.Fatal(err)
	}
	ready := func() bool { o.ollama.check(); return o.ours() }
	longWait(t, "Chimera's own", ready)
	asked := len(gh.ranges())
	p, _ := o.lastPID(t)
	interruptProgram(p)
	waitFor(t, "its end", func() bool { return !o.b.runs() })
	if err := os.Chmod(filepath.Join(o.b.ownDir(), o.b.ownExe()), 0o644); err != nil {
		t.Fatal(err)
	}
	o.ollama.check()
	for i := 0; i < 2; i++ {
		_ = o.ollama.wake(context.Background())
	}
	longWait(t, "it again", ready)
	if n := len(gh.ranges()); n != asked+1 {
		t.Errorf("downloaded %d times more", n-asked)
	}
}

// A server that's there and doesn't answer any more is started again without anybody asking for it.
func TestAnOllamaThatHangsIsStartedAgain(t *testing.T) {
	o := newOwnOllamaApp(t)
	o.packed(t, "99.0.1", nil)
	ownHangs = 2 * time.Second // it's let hang for this long, and asked for as long again
	go o.ollama.loop()
	longWait(t, "Chimera's own", o.ours)
	p, _ := o.lastPID(t)
	holdProgram(t, p)
	defer killProgram(p)
	o.ollama.Kick()
	longWait(t, "it to be missed", func() bool { return !o.running() })
	longWait(t, "another", func() bool { return o.ours() && o.starts() == 2 })
	gone(t, "the one that hung", p)
}

// A reply is asked of one that hangs, before anybody has missed it: another is started for it. And one that hangs in
// the middle of a reply doesn't have that wait for ever.
func TestAReplyDoesntWaitForAnOllamaThatHangs(t *testing.T) {
	o := newOwnOllamaApp(t)
	o.packed(t, "99.0.1", nil)
	ownHangs = 2 * time.Second
	o.ollama.check()
	if err := o.ollama.wake(context.Background()); err != nil {
		t.Fatal(err)
	}
	ask := func(what string, emit func(genEvent)) genEvent {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		return o.runLocalPrompt(ctx, submitReq{Messages: []ChatMessage{{Role: "user", Content: what}}, NeedCtx: 100, Model: "tiny:1b"}, "", emit)
	}
	p, _ := o.lastPID(t)
	holdProgram(t, p)
	defer killProgram(p)
	if ev := ask("hello", func(genEvent) {}); ev.Type != "done" || o.starts() != 2 {
		t.Fatalf("asked while it hangs: %+v, %d starts", ev, o.starts())
	}

	go o.ollama.loop()
	q, _ := o.lastPID(t)
	defer killProgram(q)
	ev := ask("slowly please", func(ev genEvent) {
		if ev.Type == "delta" {
			holdProgram(t, q)
		}
	})
	if ev.Type != "error" || ev.Error != "Ollama ended the reply early" {
		t.Fatalf("it hung in the middle: %+v", ev)
	}
	longWait(t, "another", func() bool { return o.ours() && o.starts() == 3 })

	// One that's only too busy to say its version is known by the words that go on coming.
	ollamaUse.last.Store(0)
	ollamaUse.word.Store(0)
	_, _ = countedBody{io.NopCloser(strings.NewReader("word")), func() {}}.Read(make([]byte, 4))
	if s := ollamaSilentFor(); s > time.Minute {
		t.Errorf("a word came, and it's said to be silent for %s", s)
	}
}

// Somebody closes their Ollama and writes a message at once, before Chimera has looked again.
func TestAnOllamaThatWasJustClosedIsMissedAtOnce(t *testing.T) {
	o := newOwnOllamaApp(t)
	o.packed(t, "99.0.1", nil)
	ln, err := net.Listen("tcp", "127.0.0.1:"+o.port)
	if err != nil {
		t.Fatal(err)
	}
	theirs := &http.Server{Handler: fakeOllamaAnswers("0.41.0", "tiny:1b")}
	go theirs.Serve(ln)
	o.ollama.check()
	if !o.running() || o.ours() {
		t.Fatalf("theirs: %+v", o.ollama.State())
	}
	theirs.Close()
	ev := o.runLocalPrompt(context.Background(), submitReq{Messages: []ChatMessage{{Role: "user", Content: "hello"}}, NeedCtx: 100, Model: "tiny:1b"}, "", func(genEvent) {})
	if ev.Type != "done" || !o.ours() {
		t.Fatalf("%+v, %+v", ev, o.ollama.State())
	}
}

// Somebody else's Ollama that takes long to say its version is asked all the same, rather than given up for closed. And
// where Chimera's own is switched off, a message goes without another look.
func TestASlowOllamaThatIsntChimerasIsStillAsked(t *testing.T) {
	o := newOwnOllamaApp(t)
	o.packed(t, "99.0.1", nil)
	ln, err := net.Listen("tcp", "127.0.0.1:"+o.port)
	if err != nil {
		t.Fatal(err)
	}
	var slow atomic.Bool
	var looks atomic.Int32
	answers := fakeOllamaAnswers("0.41.0", "tiny:1b")
	theirs := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/version" {
			if looks.Add(1); slow.Load() {
				<-r.Context().Done()
				return
			}
		}
		answers.ServeHTTP(w, r)
	})}
	go theirs.Serve(ln)
	defer theirs.Close()
	o.ollama.check()
	slow.Store(true)
	ask := func() genEvent {
		return o.runLocalPrompt(context.Background(), submitReq{Messages: []ChatMessage{{Role: "user", Content: "hello"}}, NeedCtx: 100, Model: "tiny:1b"}, "", func(genEvent) {})
	}
	if ev := ask(); ev.Type != "done" || !o.running() || o.starts() != 0 {
		t.Fatalf("theirs is slow: %+v, %+v, %d starts", ev, o.ollama.State(), o.starts())
	}
	o.updateConfig(func(c *Config) { c.AutoStartOllama = false })
	n := looks.Load()
	if ev := ask(); ev.Type != "done" || looks.Load() != n {
		t.Errorf("switched off: %+v, %d looks", ev, looks.Load()-n)
	}
}

// Another address is set that nothing answers at, while other programs still use Chimera's own: it's left to them for
// a while and then stopped, not taken for one that hangs.
func TestOneWhoseAddressWasLeftIsntStartedAgain(t *testing.T) {
	o := newOwnOllamaApp(t)
	o.packed(t, "99.0.1", nil)
	old := portClients
	t.Cleanup(func() { portClients = old })
	var theirs atomic.Int32
	theirs.Store(1)
	portClients = func(string, int) int { return int(theirs.Load()) }
	ownHangs = time.Second
	go o.ollama.loop()
	longWait(t, "Chimera's own", o.ours)
	p, _ := o.lastPID(t)
	o.updateConfig(func(c *Config) { c.OllamaURL = "http://127.0.0.1:1" })
	o.ollama.SetURL("http://127.0.0.1:1")
	for end := time.Now().Add(6 * time.Second); time.Now().Before(end); time.Sleep(200 * time.Millisecond) {
		o.ollama.Kick()
		if !alive(p) || o.starts() != 1 {
			t.Fatalf("taken from who used it: running %v, %d starts", alive(p), o.starts())
		}
	}
	theirs.Store(0)
	o.ollama.Kick()
	gone(t, "Chimera's own", p)
	time.Sleep(300 * time.Millisecond)
	if o.starts() != 1 {
		t.Errorf("%d starts", o.starts())
	}
}

// A server that can't be ended (a drive that's gone holds it) doesn't keep Chimera from quitting, and a folder of models
// on such a drive is still the one that was chosen.
func TestADriveThatsGoneHoldsNobody(t *testing.T) {
	o := newOwnOllamaApp(t)
	ownStopWait = 200 * time.Millisecond
	cmd := exec.Command("/bin/sleep", "60")
	newProcessGroup(cmd)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer cmd.Wait()
	defer cmd.Process.Kill()
	o.b.mu.Lock()
	o.b.proc = &ownServer{cmd: cmd, up: true, exited: make(chan struct{})} // its end never comes
	o.b.mu.Unlock()
	quit := make(chan struct{})
	go func() { o.b.stop(); close(quit) }()
	select {
	case <-quit:
	case <-time.After(20 * time.Second):
		t.Fatal("Chimera can't quit")
	}

	wait, there, asked, answer := ownStoreWait, storeThere, make(chan struct{}), make(chan struct{})
	defer func() { <-asked; ownStoreWait, storeThere = wait, there; close(answer) }()
	storeThere = func(string) bool { close(asked); <-answer; return false }
	ownStoreWait = 100 * time.Millisecond
	if got := ownStore(ollamaAppSettings{Models: "/Volumes/Away/models"}); got != "/Volumes/Away/models" {
		t.Errorf("the folder on it: %q", got)
	}
}

// The models are on a drive that isn't plugged in as Chimera starts: that's said, and once it is, they're back.
func TestModelsOnADriveThatComesLater(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("Ollama's own app is asked on a Mac")
	}
	o := newOwnOllamaApp(t)
	o.packed(t, "99.0.1", nil)
	far := filepath.Join(t.TempDir(), "Far", "models")
	db := filepath.Join(os.Getenv("HOME"), "Library", "Application Support", "Ollama", "db.sqlite")
	_ = os.MkdirAll(filepath.Dir(db), 0o755)
	runOut(10*time.Second, "/usr/bin/sqlite3", db, "CREATE TABLE settings (models TEXT, context_length INTEGER); INSERT INTO settings VALUES ('"+far+"', 0);")
	go o.ollama.loop()
	longWait(t, "Chimera's own", o.ours)
	if st := o.ollama.State(); st.Away != far || o.env(t)["OLLAMA_MODELS"] != "" {
		t.Fatalf("away: %q, started with %q", st.Away, o.env(t)["OLLAMA_MODELS"])
	}
	for i := 0; i < 3; i++ {
		o.ollama.Kick()
		time.Sleep(60 * time.Millisecond)
	}
	if o.starts() != 1 {
		t.Fatalf("%d starts without it", o.starts())
	}
	if err := os.MkdirAll(far, 0o755); err != nil {
		t.Fatal(err)
	}
	longWait(t, "one with that folder", func() bool { o.ollama.Kick(); return o.starts() == 2 && o.ours() })
	if st := o.ollama.State(); st.Away != "" || o.env(t)["OLLAMA_MODELS"] != far {
		t.Errorf("away: %q, started with %q", st.Away, o.env(t)["OLLAMA_MODELS"])
	}
}

// The settings of Ollama's own app, with the files beside them that it leaves open, and without.
func TestOllamasSettingsAreReadHoweverTheyWereLeft(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("read on a Mac")
	}
	home := filepath.Join(t.TempDir(), "a home #1")
	t.Setenv("HOME", home)
	dir := filepath.Join(home, "Library", "Application Support", "Ollama")
	_ = os.MkdirAll(dir, 0o755)
	db := filepath.Join(dir, "db.sqlite")
	runOut(10*time.Second, "/usr/bin/sqlite3", db, "PRAGMA journal_mode=WAL; CREATE TABLE settings (models TEXT, context_length INTEGER); INSERT INTO settings VALUES ('/Volumes/X/models', 131072); PRAGMA wal_checkpoint(TRUNCATE);")
	want := ollamaAppSettings{Models: "/Volumes/X/models", ContextLength: 131072}
	if s := readOllamaAppSettings(); s != want {
		t.Errorf("as its app leaves them: %+v", s)
	}
	_ = os.Remove(db + "-wal")
	_ = os.Remove(db + "-shm")
	if s := readOllamaAppSettings(); s != want {
		t.Errorf("closed properly: %+v", s)
	}
}
