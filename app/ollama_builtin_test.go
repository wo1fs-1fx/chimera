package main

import (
	"archive/tar"
	"archive/zip"
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

// TestFakeOllamaProgram is no test: it's the stand-in Ollama these tests start, this same program run
// by a small script called chimera-ollama. OLLAMA_FAKE_DIR is where it writes down each start (starts),
// what it was started with (env) and the number of a program it started itself, as Ollama starts one
// for each model (child). OLLAMA_FAKE_DO has it do something else: die at once, start or stop slowly.
func TestFakeOllamaProgram(t *testing.T) {
	dir := os.Getenv("OLLAMA_FAKE_DIR")
	if dir == "" || os.Getenv("OLLAMA_FAKE_RUN") == "" {
		t.Skip("the stand-in Ollama that other tests start")
	}
	f, _ := os.OpenFile(filepath.Join(dir, "starts"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	fmt.Fprintln(f, os.Getpid())
	f.Close()
	cwd, _ := os.Getwd()
	_ = os.WriteFile(filepath.Join(dir, "env"), []byte(strings.Join(append(os.Environ(), "CWD="+cwd, "ARGS="+strings.Join(os.Args, " ")), "\n")), 0o644)
	switch os.Getenv("OLLAMA_FAKE_DO") {
	case "die":
		fmt.Println("time=now level=INFO msg=\"server config\"")
		fmt.Println("Error: no graphics card will have it")
		os.Exit(1)
	case "slow":
		time.Sleep(1500 * time.Millisecond)
	case "taken":
		fmt.Println("Error: listen tcp " + os.Getenv("OLLAMA_HOST") + ": bind: address already in use")
		os.Exit(1)
	}
	ln, err := net.Listen("tcp", os.Getenv("OLLAMA_HOST"))
	if err != nil {
		fmt.Println("Error:", err)
		os.Exit(1)
	}
	child := exec.Command("/bin/sleep", "120")
	_ = child.Start()
	_ = os.WriteFile(filepath.Join(dir, "child"), []byte(strconv.Itoa(child.Process.Pid)), 0o644)
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGINT, syscall.SIGTERM)
	go func() {
		<-sig
		if os.Getenv("OLLAMA_FAKE_DO") == "lingers" {
			time.Sleep(700 * time.Millisecond)
		}
		_ = child.Process.Kill()
		os.Exit(0)
	}()
	model := "tiny:1b"
	if m := os.Getenv("OLLAMA_FAKE_MODEL"); m != "" {
		model = m
	}
	_ = http.Serve(ln, fakeOllamaAnswers("0.40.21", model))
	os.Exit(0)
}

// fakeOllamaAnswers is an Ollama with one model, which uses tools with OLLAMA_FAKE_TOOLS set. Asked "slowly", it takes
// its time over the answer, and "with a command" it wants to run one first. Its model is in the memory while the file
// that OLLAMA_FAKE_LOADED names is there.
func fakeOllamaAnswers(version, model string) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/version", func(w http.ResponseWriter, _ *http.Request) { writeJSON(w, 200, map[string]string{"version": version}) })
	mux.HandleFunc("/api/tags", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, 200, map[string]any{"models": []any{map[string]any{"name": model, "model": model, "size": 800_000_000, "digest": "d1",
			"details": map[string]any{"family": "llama", "parameter_size": "1.2B", "quantization_level": "Q4_K_M"}}}})
	})
	mux.HandleFunc("/api/ps", func(w http.ResponseWriter, _ *http.Request) {
		loaded := []any{}
		if at := os.Getenv("OLLAMA_FAKE_LOADED"); at != "" && fileExists(at) {
			loaded = append(loaded, map[string]any{"name": model, "model": model, "digest": "d1"})
		}
		writeJSON(w, 200, map[string]any{"models": loaded})
	})
	mux.HandleFunc("/api/show", func(w http.ResponseWriter, _ *http.Request) {
		caps, window := []string{"completion", "thinking", "vision"}, 8192
		if os.Getenv("OLLAMA_FAKE_TOOLS") != "" {
			caps, window = append(caps, "tools"), 32768
		}
		writeJSON(w, 200, map[string]any{"capabilities": caps, "thinking": map[string]any{"values": []any{false, "low", "high"}, "default": "low"}, "model_info": map[string]any{
			"general.architecture": "llama", "llama.context_length": window, "llama.block_count": 16, "llama.attention.head_count": 8,
			"llama.attention.head_count_kv": 8, "llama.embedding_length": 1024}})
	})
	mux.HandleFunc("/api/chat", func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		if dir := os.Getenv("OLLAMA_FAKE_DIR"); dir != "" {
			_ = os.WriteFile(filepath.Join(dir, "asked"), b, 0o644)
		}
		n := 1
		if bytes.Contains(b, []byte("slowly")) {
			n = 15
		}
		if bytes.Contains(b, []byte("with a command")) && !bytes.Contains(b, []byte(`"role":"tool"`)) {
			fmt.Fprintln(w, `{"message":{"role":"assistant","content":"","tool_calls":[{"id":"call_1","function":{"index":0,"name":"run_command","arguments":{"command":"echo done"}}}]},"done":false}`)
			n = 0
		}
		for i := 0; i < n; i++ {
			fmt.Fprintln(w, `{"message":{"role":"assistant","content":"hello "},"done":false}`)
			w.(http.Flusher).Flush()
			if n > 1 {
				time.Sleep(100 * time.Millisecond)
			}
		}
		fmt.Fprintln(w, `{"message":{"role":"assistant","content":""},"done":true,"done_reason":"stop","eval_count":2,"eval_duration":1000000}`)
	})
	return mux
}

// ownOllamaApp is an app whose own Ollama is the stand-in, on a port and with a home folder of its
// own. Nothing installed on this computer is looked at, or could be opened.
type ownOllamaApp struct {
	*App
	b      *builtinOllama
	fake   string // the stand-in's folder (OLLAMA_FAKE_DIR)
	port   string
	opened atomic.Int32 // how often an installed Ollama would have been opened
}

// again is the same Chimera opened again: the same data folder, port and packed Ollama.
func (o *ownOllamaApp) again(t *testing.T) *ownOllamaApp {
	t.Helper()
	o.Quit()
	o.b.stop()
	n := &ownOllamaApp{App: NewApp(o.dataDir, 0, 0, ""), fake: o.fake, port: o.port}
	n.b = n.ollama.builtin
	n.b.installed, n.b.anyInstalled, n.b.system, n.b.pins, n.b.exe = o.b.installed, o.b.anyInstalled, o.b.system, o.b.pins, o.b.exe
	t.Cleanup(func() { n.Quit(); n.b.stop() })
	return n
}

func newOwnOllamaApp(t *testing.T, change ...func(*Config)) *ownOllamaApp {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in is a shell script")
	}
	home := t.TempDir()
	o := &ownOllamaApp{fake: t.TempDir(), port: strconv.Itoa(freePort(t))}
	for k, v := range map[string]string{"HOME": home, "CHIMERA_TEST_OLLAMA_PORT": o.port, "OLLAMA_HOST": "", "OLLAMA_MODELS": "", "CHIMERA_NO_BUILTIN_OLLAMA": "",
		"OLLAMA_CONTEXT_LENGTH": "", "OLLAMA_FAKE_DIR": o.fake, "OLLAMA_FAKE_RUN": "1", "OLLAMA_FAKE_DO": "", "OLLAMA_FAKE_TOOLS": "", "OLLAMA_FAKE_MODEL": "", "MY_SECRET_TOKEN": "not for Ollama", "HTTPS_PROXY": "http://proxy.example.com:3128"} {
		t.Setenv(k, v)
	}
	os.Unsetenv("OLLAMA_CONTEXT_LENGTH")
	t.Setenv(placesVar, "") // whoever runs the tests may have it set
	os.Unsetenv(placesVar)
	oldWaits, oldLook, oldStart, oldStop, oldRuns, oldOpen, oldStore, oldApp, oldFresh, oldHangs := ownWaits, ownSecondLook, ownStartWait, ownStopWait, ollamaAppRuns, openInstalledOllama, chosenStore.Load(), ownAppWait, ownDoorFresh, ownHangs
	ownWaits = []time.Duration{100 * time.Millisecond, 200 * time.Millisecond, 400 * time.Millisecond, time.Second, time.Hour}
	ownSecondLook, ownStartWait, ownStopWait = 50*time.Millisecond, 45*time.Second, 2*time.Second
	ollamaAppRuns = func() bool { return false }
	openInstalledOllama = func() error { o.opened.Add(1); return nil }
	ollamaUse.last.Store(0)

	dir := t.TempDir()
	cfg := loadConfig(dir)
	cfg.AutoStartOllama = true
	for _, c := range change {
		c(&cfg)
	}
	if err := saveConfig(dir, cfg); err != nil {
		t.Fatal(err)
	}
	o.App = NewApp(dir, 0, 0, "")
	o.b = o.ollama.builtin
	o.b.installed = func() (ollamaRuntime, bool) { return ollamaRuntime{}, false }
	o.b.anyInstalled = func() bool { return false }
	t.Cleanup(func() {
		o.Quit()
		o.b.stop()
		ownWaits, ownSecondLook, ownStartWait, ownStopWait, ollamaAppRuns, openInstalledOllama, ownAppWait, ownDoorFresh, ownHangs = oldWaits, oldLook, oldStart, oldStop, oldRuns, oldOpen, oldApp, oldFresh, oldHangs
		if oldStore != nil {
			chosenStore.Store(oldStore)
		} else {
			chosenStore.Store("")
		}
	})
	return o
}

// fakeOllamaScript is the stand-in as a program of its own.
func fakeOllamaScript(t *testing.T) string {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	return "#!/bin/sh\nexec '" + strings.ReplaceAll(exe, "'", `'\''`) + "' -test.run '^TestFakeOllamaProgram$' -- \"$@\"\n"
}

// fakeLlamaServer is the program Ollama runs its models in: asked for the graphics chips, it writes that
// down in the home folder (no other variable of the test's reaches it), and does what warm-do there says.
const fakeLlamaServer = `#!/bin/sh
echo "$@ after $(cat "$OLLAMA_FAKE_DIR/starts" "$HOME/starts" 2>/dev/null | wc -l) starts" >> "$HOME/warmed"
[ -f "$HOME/warm-do" ] && . "$HOME/warm-do"
exit 0
`

// packed gives the app a packed Ollama of its own, as the Mac app has one, and returns its folder
// before packing and the packed file. change may spoil the folder before it's packed.
func (o *ownOllamaApp) packed(t *testing.T, version string, change func(dir string)) (pack string) {
	t.Helper()
	if _, err := os.Stat("/usr/bin/tar"); err != nil || runtime.GOOS != "darwin" {
		t.Skip("needs macOS's tar")
	}
	in := t.TempDir()
	files := map[string]string{ollamaExeName: fakeOllamaScript(t), "llama-server": fakeLlamaServer, "mlx_metal_v3/libmlx.dylib": strings.Repeat("not really a library\n", 400), "licenses/OLLAMA_LICENSE": ollamaLicense}
	o.b.system = "darwin-arm64"
	o.b.pins = ollamaPins{Version: version, Releases: map[string]pinnedFile{}}
	for name, text := range files {
		p := filepath.Join(in, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		mode := os.FileMode(0o644)
		if name == ollamaExeName || name == "llama-server" {
			mode = 0o755
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil { // its mode comes from the list
			t.Fatal(err)
		}
		o.b.pins.Mac = append(o.b.pins.Mac, pinnedFile{Path: name, Size: int64(len(text)), SHA256: hexSum([]byte(text)), Mode: mode})
	}
	if change != nil {
		change(in)
	}
	app := filepath.Join(t.TempDir(), "Chimera.app", "Contents")
	if err := os.MkdirAll(filepath.Join(app, "Resources"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(app, "MacOS"), 0o755); err != nil {
		t.Fatal(err)
	}
	pack = filepath.Join(app, "Resources", o.b.pins.packName())
	cmd := exec.Command("/usr/bin/tar", "-cJf", pack, "-C", in, ".")
	cmd.Env = append(os.Environ(), "COPYFILE_DISABLE=1")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	o.b.exe = filepath.Join(app, "MacOS", "chimera")
	return pack
}

func hexSum(b []byte) string { s := sha256.Sum256(b); return hex.EncodeToString(s[:]) }

func (o *ownOllamaApp) starts() int {
	b, _ := os.ReadFile(filepath.Join(o.fake, "starts"))
	return bytes.Count(b, []byte("\n"))
}

// lastPID is the stand-in's number at its last start, and its child's.
func (o *ownOllamaApp) lastPID(t *testing.T) (server, child int) {
	t.Helper()
	b, _ := os.ReadFile(filepath.Join(o.fake, "starts"))
	lines := strings.Fields(string(b))
	if len(lines) == 0 {
		t.Fatal("it was never started")
	}
	server, _ = strconv.Atoi(lines[len(lines)-1])
	c, _ := os.ReadFile(filepath.Join(o.fake, "child"))
	child, _ = strconv.Atoi(string(c))
	return server, child
}

func (o *ownOllamaApp) env(t *testing.T) map[string]string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(o.fake, "env"))
	if err != nil {
		t.Fatal(err)
	}
	m := map[string]string{}
	for _, l := range strings.Split(string(b), "\n") {
		k, v, _ := strings.Cut(l, "=")
		m[k] = v
	}
	return m
}

func (o *ownOllamaApp) running() bool { s := o.ollama.State(); return s.Status == "running" }
func (o *ownOllamaApp) ours() bool    { s := o.ollama.State(); return s.Status == "running" && s.Ours }

func alive(pid int) bool { return pid > 1 && programRuns(pid) }

func gone(t *testing.T, what string, pid int) {
	t.Helper()
	waitFor(t, what+" to be gone", func() bool { return !alive(pid) })
}

// longWait is waitFor with more patience, for what takes a program or two.
func longWait(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(time.Minute); !ok(); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("waited a minute for %s", what)
		}
	}
}

func TestTheListOfOllamasFilesIsWhole(t *testing.T) {
	p, err := readOllamaPins(ollamaRuntimeList)
	if err != nil {
		t.Fatal(err)
	}
	for _, sys := range []string{"darwin-arm64", "linux-amd64", "windows-amd64"} {
		if r := p.Releases[sys]; r.Size < 100e6 || r.Path == "" {
			t.Errorf("no release for %s: %+v", sys, r)
		}
	}
	have := map[string]pinnedFile{}
	var total int64
	for _, f := range p.Mac {
		have[f.Path] = f
		total += f.Size
	}
	for _, f := range []string{ollamaExeName, "llama-server", "llama-quantize", "mlx_metal_v3/libmlx.dylib"} {
		if have[f].Mode != 0o755 {
			t.Errorf("%s isn't in the Mac's list as a program or library", f)
		}
	}
	for _, f := range []string{"OLLAMA_LICENSE", "LLAMA_CPP_LICENSE", "MLX_LICENSE", "GO_LICENSE"} {
		if have["licenses/"+f].Size == 0 {
			t.Errorf("%s isn't in the Mac's list", f)
		}
	}
	if total < 300e6 || total > 700e6 {
		t.Errorf("the Mac's files come to %d bytes", total)
	}
	if len(ollamaExeName) > 15 {
		t.Error("Linux knows programs by the first 15 letters of their names")
	}
	sum := strings.Repeat("a", 64)
	for _, bad := range []string{
		"", "version 1.2.3\nmac " + sum + " 12 755 ../out", "version 1.2.3\nmac " + sum + " 12 755 /etc/out", "version 1.2.3\nmac " + sum + " 12 755 a//b",
		"version 1.2.3\nmac abc 12 755 a", "version 1.2.3\nmac " + sum + " twelve 755 a", "version 1.2.3\nmac " + sum + " 12 4755 a", "version new",
		"version 1.2.3\nrelease linux-amd64 ../x 12 " + sum, "version 1.2.3\nsomething else",
	} {
		if _, err := readOllamaPins(bad); err == nil {
			t.Errorf("this list was taken: %q", bad)
		}
	}
}

// The heart of it: nothing answers, so Chimera unpacks its own, starts it, lists its models, and stops
// it, with what it started, as it quits.
func TestChimeraStartsItsOwnOllamaWhenNoneAnswers(t *testing.T) {
	o := newOwnOllamaApp(t)
	t.Setenv("OLLAMA_KEEP_ALIVE", "7m")
	o.packed(t, "99.0.1", nil)
	o.ollama.check()
	if st := o.ollama.State(); st.Status != "starting" || !st.CanStart {
		t.Errorf("after the first look, with one about to be started, the page is told %+v", st)
	}
	go o.ollama.loop()
	longWait(t, "Chimera's own Ollama", o.ours)
	st := o.ollama.State()
	if len(st.Models) != 1 || st.Models[0].Name != "tiny:1b" || st.Error != "" || st.Getting != nil {
		t.Fatalf("the state: %+v", st)
	}
	if o.starts() != 1 || o.opened.Load() != 0 {
		t.Fatalf("started %d times, and an installed one opened %d times", o.starts(), o.opened.Load())
	}
	env := o.env(t)
	dir := filepath.Join(o.dataDir, "ollama", "99.0.1")
	for k, want := range map[string]string{"OLLAMA_HOST": "127.0.0.1:" + o.port, "OLLAMA_CONTEXT_LENGTH": "32768", "OLLAMA_KEEP_ALIVE": "7m",
		"HTTPS_PROXY": "http://proxy.example.com:3128", "HOME": os.Getenv("HOME"), "MY_SECRET_TOKEN": "", "CHIMERA_TEST_OLLAMA_PORT": "", "OLLAMA_NOPRUNE": "", "OLLAMA_MODELS": ""} {
		if env[k] != want {
			t.Errorf("it was started with %s=%q, want %q", k, env[k], want)
		}
	}
	if realDir(env["CWD"]) != realDir(dir) || !strings.HasSuffix(env["ARGS"], " serve") {
		t.Errorf("it ran in %s with %s", env["CWD"], env["ARGS"])
	}
	if st, err := os.Stat(filepath.Join(dir, ollamaExeName)); err != nil || st.Mode().Perm() != 0o755 {
		t.Errorf("its program: %v %v", st, err)
	}
	if left, _ := filepath.Glob(filepath.Join(o.dataDir, "ollama", ownTempPrefix+"*")); len(left) != 0 {
		t.Errorf("left behind: %v", left)
	}
	if w := o.workNow(); len(w.Items) != 0 {
		t.Errorf("still under way: %v", w.words())
	}
	server, child := o.lastPID(t)
	o.Quit()
	began := time.Now()
	o.b.stop()
	if took := time.Since(began); took > 2*time.Second {
		t.Errorf("stopping took %s", took)
	}
	gone(t, "the server", server)
	gone(t, "what it started", child)
	if o.b.begin(true).err == nil {
		t.Error("it can still be started while Chimera quits")
	}

	// The next start needs no unpacking: the file could even be gone.
	if _, ok := o.b.ownReady(true); !ok {
		t.Error("it isn't whole after all")
	}
}

func TestAnOllamaThatAnswersIsUsedAndNeverStopped(t *testing.T) {
	o := newOwnOllamaApp(t)
	o.packed(t, "99.0.1", nil)
	ln, err := net.Listen("tcp", "127.0.0.1:"+o.port)
	if err != nil {
		t.Fatal(err)
	}
	theirs := &http.Server{Handler: fakeOllamaAnswers("0.12.3", "theirs:8b")}
	go theirs.Serve(ln)
	defer theirs.Close()
	go o.ollama.loop()
	longWait(t, "their Ollama to be seen", o.running)
	for i := 0; i < 5; i++ {
		o.ollama.Kick()
		time.Sleep(50 * time.Millisecond)
	}
	if err := o.ollama.Start(time.Second, true); err != nil {
		t.Fatal(err)
	}
	st := o.ollama.State()
	if st.Ours || st.Version != "0.12.3" || o.starts() != 0 || fileExists(filepath.Join(o.dataDir, "ollama")) {
		t.Fatalf("theirs wasn't left as it is: %+v, %d starts", st, o.starts())
	}
	o.b.stop()
	if !o.b.answers(context.Background(), time.Second) {
		t.Fatal("their Ollama was stopped")
	}

	// It goes away: Chimera's own takes over, by itself.
	o.b.quitting = false
	theirs.Close()
	o.ollama.Kick()
	longWait(t, "Chimera's own to take over", o.ours)
}

// An Ollama that's being restarted (an update of it, say) is gone for a moment: that's no reason to
// start another.
func TestAnOllamaBeingRestartedIsntReplaced(t *testing.T) {
	o := newOwnOllamaApp(t)
	o.packed(t, "99.0.1", nil)
	serve := func(version string) *http.Server {
		ln, err := net.Listen("tcp", "127.0.0.1:"+o.port)
		if err != nil {
			t.Fatal(err)
		}
		s := &http.Server{Handler: fakeOllamaAnswers(version, "theirs:8b")}
		go s.Serve(ln)
		return s
	}
	look := func() bool { // one look, and whether a start came of it
		o.ollama.check()
		o.b.tend()
		o.b.mu.Lock()
		defer o.b.mu.Unlock()
		return o.b.turn != nil
	}
	s := serve("0.12.3")
	if look() || !o.running() {
		t.Fatal("theirs isn't used")
	}
	s.Close()
	if look() || o.running() {
		t.Fatal("one look that found none was enough to start another")
	}
	s = serve("0.12.4")
	if look() || o.ollama.State().Version != "0.12.4" {
		t.Fatal("theirs isn't used once it's back")
	}
	s.Close()
	if look() || !look() {
		t.Fatal("gone for good, it isn't replaced after two looks")
	}
	longWait(t, "Chimera's own", o.ours)
}

// Ollama's own app, or the service its installer makes on Linux, starts with the computer, as Chimera
// may: it gets some time before Chimera starts one itself.
func TestAnOllamaThatStartsWithTheComputerComesFirst(t *testing.T) {
	for _, system := range []string{"darwin-arm64", "linux-amd64"} {
		t.Run(system, func(t *testing.T) { comesFirst(t, system) })
	}
}

func comesFirst(t *testing.T, system string) {
	o := newOwnOllamaApp(t)
	if system == "darwin-arm64" {
		o.packed(t, "0.1.0", nil) // older than the one installed
	}
	o.b.system = system
	script := filepath.Join(t.TempDir(), "ollama")
	_ = os.WriteFile(script, []byte(fakeOllamaScript(t)), 0o755)
	o.b.anyInstalled = func() bool { return true }
	o.b.installed = func() (ollamaRuntime, bool) {
		return ollamaRuntime{Version: "0.12.3", Dir: filepath.Dir(script), Exe: script}, true
	}
	var coming atomic.Bool
	coming.Store(true)
	ollamaAppRuns = coming.Load
	ownAppWait = 2 * time.Second
	look := func() bool {
		o.ollama.check()
		o.b.tend()
		o.b.mu.Lock()
		defer o.b.mu.Unlock()
		return o.b.turn != nil
	}
	for i := 0; i < 4; i++ {
		if look() {
			t.Fatal("it took the port from the one that was about to have it")
		}
		time.Sleep(50 * time.Millisecond)
	}
	time.Sleep(ownAppWait)
	if !look() {
		t.Fatal("one that never comes is waited for without end")
	}
	longWait(t, "the installed one, run by Chimera", o.ours)
	o.b.stop()

	// With nothing of the kind there's nothing to wait for.
	n := newOwnOllamaApp(t)
	if system == "darwin-arm64" {
		n.packed(t, "0.1.0", nil)
	}
	n.b.system, n.b.installed, n.b.anyInstalled = system, o.b.installed, o.b.anyInstalled
	n.ollama.check()
	n.b.tend()
	n.ollama.check()
	n.b.tend()
	longWait(t, "the installed one at once", func() bool { n.ollama.check(); return n.ours() })
}

// Switched off in Settings, Chimera's own stops once nothing uses it, and none is started after it.
func TestSwitchedOffItStopsOnceNothingUsesIt(t *testing.T) {
	o := newOwnOllamaApp(t)
	o.packed(t, "99.0.1", nil)
	go o.ollama.loop()
	longWait(t, "Chimera's own Ollama", o.ours)
	server, _ := o.lastPID(t)
	ollamaUse.last.Store(time.Now().Add(-time.Minute).UnixNano())
	ev := o.runLocalPrompt(context.Background(), submitReq{Messages: []ChatMessage{{Role: "user", Content: "slowly please"}}, NeedCtx: 100, Model: "tiny:1b"}, "", func(ev genEvent) {
		if ev.Type == "assigned" { // just before its request goes out, so nothing has used Ollama yet
			o.updateConfig(func(c *Config) { c.AutoStartOllama = false })
			o.ollama.check()
			o.b.tend()
		}
		o.ollama.Kick()
	})
	if ev.Type != "done" || !o.ours() {
		t.Fatalf("a reply was cut off: %+v", ev)
	}
	ollamaUse.last.Store(time.Now().Add(-time.Minute).UnixNano())
	o.ollama.Kick()
	gone(t, "Chimera's own", server)
	longWait(t, "the page to hear of it", func() bool { return !o.running() })
	for i := 0; i < 4; i++ {
		o.ollama.Kick()
		time.Sleep(60 * time.Millisecond)
	}
	if st := o.ollama.State(); st.CanStart || st.Ours || o.starts() != 1 || o.opened.Load() != 0 {
		t.Fatalf("after it was switched off: %+v, %d starts, %d opened", st, o.starts(), o.opened.Load())
	}
	// Switched on again, it's back.
	o.updateConfig(func(c *Config) { c.AutoStartOllama = true })
	o.ollama.Kick()
	longWait(t, "Chimera's own again", o.ours)

	// Quitting Chimera stops it: not left to the watchdog, which is for a Chimera that's killed.
	server, child := o.lastPID(t)
	o.Quit()
	o.Shutdown()
	for what, pid := range map[string]int{"the server": server, "what it started": child} {
		gone(t, what, pid) // killed as Chimera quits: macOS takes a moment to clear it away
	}
}

// Tests, test copies and people who run Ollama somewhere else: none of them gets one started, or the
// installed one opened.
func TestNoOllamaIsStartedWhereItMustNotBe(t *testing.T) {
	for name, set := range map[string]func(t *testing.T, o *ownOllamaApp){
		"--ollama given":     func(t *testing.T, o *ownOllamaApp) { o.ollamaOverride = "http://127.0.0.1:" + o.port },
		"the variable set":   func(t *testing.T, o *ownOllamaApp) { t.Setenv("CHIMERA_NO_BUILTIN_OLLAMA", "1") },
		"switched off":       func(t *testing.T, o *ownOllamaApp) { o.updateConfig(func(c *Config) { c.AutoStartOllama = false }) },
		"another port":       func(t *testing.T, o *ownOllamaApp) { o.ollama.SetURL("http://127.0.0.1:1") },
		"another computer's": func(t *testing.T, o *ownOllamaApp) { o.ollama.SetURL("http://192.0.2.7:" + o.port) },
	} {
		t.Run(name, func(t *testing.T) {
			o := newOwnOllamaApp(t)
			o.packed(t, "99.0.1", nil)
			o.b.anyInstalled = func() bool { return true }
			set(t, o)
			if name != "another computer's" {
				for i := 0; i < 4; i++ {
					o.ollama.check()
					o.b.tend()
				}
			}
			if err := o.ollama.wake(context.Background()); !errors.Is(err, errOllamaOff) {
				t.Errorf("something that needs one hears: %v", err)
			}
			if o.starts() != 0 || o.opened.Load() != 0 {
				t.Errorf("%d started, %d opened", o.starts(), o.opened.Load())
			}
			if st := o.ollama.State(); st.CanStart {
				t.Errorf("the page is told Chimera starts one: %+v", st)
			}
			// The button on the page still opens the installed one where that's any use.
			if o.b.app.ollamaOverride != "" || strings.HasPrefix(name, "another") {
				if err := o.ollama.Start(time.Millisecond, true); err == nil || !strings.HasPrefix(err.Error(), "Nothing answers at http://") {
					t.Errorf("the button says %v", err)
				}
				if o.opened.Load() != 0 {
					t.Error("an Ollama was opened that Chimera doesn't look for there")
				}
			} else if o.ollama.Start(time.Millisecond, true); o.opened.Load() != 1 {
				t.Error("the button doesn't open the installed one")
			}
		})
	}
}

func TestOneThatStopsByItselfComesBack(t *testing.T) {
	o := newOwnOllamaApp(t)
	o.packed(t, "99.0.1", nil)
	go o.ollama.loop()
	longWait(t, "Chimera's own Ollama", o.ours)
	server, child := o.lastPID(t)
	if err := killProgram(server); err != nil {
		t.Fatal(err)
	}
	gone(t, "what the killed one had started", child) // or it would keep a model's memory for good
	longWait(t, "the page to hear of it", func() bool { return !o.ours() || o.starts() == 2 })
	if st := o.ollama.State(); st.Error != "" || st.Status != "running" && st.Status != "starting" {
		t.Errorf("one end, mended in a moment, shows as %+v", st)
	}
	longWait(t, "it to come back", func() bool { return o.starts() == 2 && o.ours() })
	now, _ := o.lastPID(t)
	if now == server || !alive(now) {
		t.Fatalf("the new one is %d, the old one was %d", now, server)
	}

	// One that dies at every start is tried a few times, further and further apart, then left for a
	// good while; the page says why, in its own words.
	t.Setenv("OLLAMA_FAKE_DO", "die")
	_ = killProgram(now)
	longWait(t, "it to give up for now", func() bool {
		o.b.mu.Lock()
		defer o.b.mu.Unlock()
		return time.Until(o.b.next) > 30*time.Minute
	})
	st := o.ollama.State()
	if st.Status != "stopped" || !st.CanStart || st.Error != "Ollama didn't start: no graphics card will have it" {
		t.Fatalf("the page is told %+v", st)
	}
	tries := o.starts()
	if tries < 5 || tries > 7 {
		t.Errorf("started %d times", tries)
	}
	o.ollama.Kick()
	time.Sleep(300 * time.Millisecond)
	if o.starts() != tries {
		t.Error("it goes on trying")
	}
	// Whoever needs it now gets it tried again at once, and hears why it won't.
	if err := o.ollama.wake(context.Background()); err == nil || err.Error() != "Ollama didn't start: no graphics card will have it" {
		t.Errorf("wake says %v", err)
	}
	t.Setenv("OLLAMA_FAKE_DO", "")
	if err := o.ollama.Start(time.Second, true); err != nil {
		t.Fatal(err)
	}
	if st := o.ollama.State(); !st.Ours || st.Error != "" {
		t.Errorf("after it was started by hand: %+v", st)
	}
}

// Another program sits on Ollama's port: that's said in plain words, and it's started once the port is free.
func TestAPortThatsTakenIsSaidPlainly(t *testing.T) {
	o := newOwnOllamaApp(t)
	o.packed(t, "99.0.1", nil)
	says := "Ollama didn't start: another program on this computer is using port " + o.port + ", which is Ollama's"
	ln, err := net.Listen("tcp", "127.0.0.1:"+o.port)
	if err != nil {
		t.Fatal(err)
	}
	other := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, "<h1>A page of Alex's</h1>") })}
	go other.Serve(ln)
	defer other.Close()
	o.ollama.check()
	if err := o.ollama.wake(context.Background()); err == nil || err.Error() != says || o.starts() != 0 {
		t.Fatalf("it says %v, and %d were started", err, o.starts())
	}
	// Or it takes the port just before the server does.
	other.Close()
	t.Setenv("OLLAMA_FAKE_DO", "taken")
	if err := o.ollama.wake(context.Background()); err == nil || err.Error() != says || o.starts() != 1 {
		t.Fatalf("it says %v, and %d were started", err, o.starts())
	}
	if st := o.ollama.State(); st.Status != "stopped" || st.Error != says {
		t.Errorf("the page is told %+v", st)
	}
	t.Setenv("OLLAMA_FAKE_DO", "")
	go o.ollama.loop()
	longWait(t, "it to start once the port is free", o.ours)
}

// What macOS does for the first use of the graphics chip takes longer than Ollama waits for it, on an
// older Mac: it's done before the server starts, each time (macOS doesn't keep it for good).
func TestTheGraphicsChipIsReadyBeforeOllamaLooks(t *testing.T) {
	o := newOwnOllamaApp(t)
	o.packed(t, "99.0.1", nil)
	home := os.Getenv("HOME")
	do := func(sh string) {
		if err := os.WriteFile(filepath.Join(home, "warm-do"), []byte(sh), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// It's waited for: the server isn't there until it's over.
	do(`sleep 0.7; echo over >> "$HOME/warmed"`)
	oldWait := ownWarmWait
	defer func() { ownWarmWait = oldWait }()
	var early atomic.Bool
	go func() {
		for i := 0; i < 3000 && o.starts() == 0; i++ { // on a busy computer it takes its time
			time.Sleep(10 * time.Millisecond)
		}
		if o.starts() > 0 {
			b, _ := os.ReadFile(filepath.Join(home, "warmed"))
			early.Store(!strings.Contains(string(b), "over"))
		}
	}()
	if err := o.ollama.Start(time.Second, false); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(filepath.Join(home, "warmed"))
	if got := strings.Fields(string(b)); len(got) != 5 || got[0] != "--list-devices" || got[4] != "over" || early.Load() {
		t.Fatalf("before the server: %q (the server came first: %v)", b, early.Load())
	}
	// One that fails, and one that never ends, don't keep it from starting.
	for _, sh := range []string{"echo no chip here; exit 3", "exec sleep 60"} {
		do(sh)
		ownWarmWait = 400 * time.Millisecond
		server, _ := o.lastPID(t)
		_ = killProgram(server)
		gone(t, "the server", server)
		o.ollama.check()
		began := time.Now()
		if err := o.ollama.Start(time.Second, false); err != nil || time.Since(began) > 10*time.Second {
			t.Fatalf("after %q: %v in %s", sh, err, time.Since(began))
		}
	}
	// Quitting doesn't wait for it.
	ownWarmWait = time.Minute
	server, _ := o.lastPID(t)
	_ = killProgram(server)
	gone(t, "the server", server)
	o.ollama.check()
	starts := o.starts()
	var before bytes.Buffer
	fmt.Fprintln(&before, "the last one's log")
	_ = os.WriteFile(o.b.logPath(), before.Bytes(), 0o644)
	turn := o.b.begin(false)
	time.Sleep(300 * time.Millisecond)
	began := time.Now()
	o.b.stop()
	if <-turn.done; time.Since(began) > 7*time.Second || turn.err == nil || o.starts() != starts {
		t.Fatalf("quitting took %s: %v, %d starts", time.Since(began), turn.err, o.starts()-starts)
	}
	if log, _ := os.ReadFile(o.b.logPath()); len(log) == 0 || before.String() != string(log) { // each start begins a new one
		t.Fatalf("a server was started for nothing: its log was %q, now %q", before.String(), log)
	}
}

func TestWhyAnOllamaEndedIsReadFromItsLog(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ollama.log")
	work := `time=2026-12-22T21:09:08.044-06:00 level=INFO source=routes.go:2516 msg="Ollama cloud disabled: false"
[GIN] 2026/12/22 - 21:09:05 | 200 |    2.21s |       127.0.0.1 | POST     "/api/chat"
`
	models := "srv  llama_server: initializing ...\nslot launch_slot_: id 0 | processing task\n"
	trace := "[signal SIGSEGV: segmentation violation code=0x2 addr=0x0 pc=0x1]\n\ngoroutine 1 [running]:\nmain.main()\n\t/build/main.go:10 +0x1c\nexit status 2\n"
	ended := func(sh string) *os.ProcessState {
		cmd := exec.Command("/bin/sh", "-c", sh)
		_ = cmd.Run()
		return cmd.ProcessState
	}
	// Crashed: by a signal that macOS doesn't show the person a "quit unexpectedly" for, as it does for an abort.
	killed, crashed, failed := ended("kill -9 $$"), ended("kill -ALRM $$"), ended("exit 1")
	for _, c := range []struct {
		log  string
		end  *os.ProcessState
		want string
	}{
		{work, failed, ""},
		{"", nil, ""},
		{work, killed, "something else on this computer ended it"},
		{work + models, killed, "something else on this computer ended it"},
		{work + models, crashed, "it crashed (alarm clock)"},
		{work + "Error: listen tcp 127.0.0.1:11434: bind: address already in use\n", failed, "listen tcp 127.0.0.1:11434: bind: address already in use"},
		{work + "panic: runtime error: index out of range [3] with length 3\n" + trace, failed, "panic: runtime error: index out of range [3] with length 3"},
		{work + `time=2026-12-22T21:09:08.044-06:00 level=ERROR source=serve.go:7 msg="can't use the model store" error="open \"/Volumes/Models\": permission denied"` + "\n", failed,
			`can't use the model store: open "/Volumes/Models": permission denied`},
		{work + "time=now level=ERROR source=x.go:1 msg=stopped\n" + models, failed, "stopped"},
		// An error it went on working after isn't why.
		{"time=now level=ERROR source=x.go:1 msg=\"a model wouldn't load\"\n" + work, killed, "something else on this computer ended it"},
		{"Error: an older one\n" + work, failed, ""},
	} {
		if err := os.WriteFile(path, []byte(c.log), 0o644); err != nil {
			t.Fatal(err)
		}
		if got := ollamaEndWords(path, c.end); !strings.EqualFold(got, c.want) {
			t.Errorf("after\n%s(%v) it says %q, want %q", c.log, c.end, got, c.want)
		}
	}
	if got := ollamaEndWords(path+".gone", failed); got != "" {
		t.Errorf("with no log: %q", got)
	}
}

func TestEverythingThatNeedsOllamaAtOnceStartsOne(t *testing.T) {
	o := newOwnOllamaApp(t)
	o.packed(t, "99.0.1", nil)
	t.Setenv("OLLAMA_FAKE_DO", "slow")
	go o.ollama.loop()
	var wg sync.WaitGroup
	errs := make(chan error, 20)
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); errs <- o.ollama.wake(context.Background()) }()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	if !o.running() || len(o.ollama.State().Models) != 1 {
		t.Fatalf("its models aren't known yet as the first one goes on: %+v", o.ollama.State())
	}
	if n := o.starts(); n != 1 {
		t.Fatalf("%d were started", n)
	}
}

func TestAChatStartsOllama(t *testing.T) {
	o := newOwnOllamaApp(t)
	o.packed(t, "99.0.1", nil)
	o.sys = SysInfo{OS: "macOS", RAMGB: 64}
	var said []string
	ask := func() genEvent {
		said = nil
		return o.runLocalPrompt(context.Background(), submitReq{Messages: []ChatMessage{{Role: "user", Content: "hi"}}, NeedCtx: 100}, "", func(ev genEvent) {
			said = append(said, ev.Type+": "+ev.Reason+ev.Content+ev.Model)
		})
	}
	if ev := ask(); ev.Type != "done" || strings.Join(said, "; ") != "status: Starting Ollama…; assigned: tiny:1b; delta: hello " {
		t.Fatalf("%+v after %q", ev, said)
	}
	if ev := ask(); ev.Type != "done" || strings.HasPrefix(said[0], "status") {
		t.Fatalf("a chat with Ollama up: %+v after %q", ev, said)
	}
	// When it can't be started, the reply says why.
	server, _ := o.lastPID(t)
	t.Setenv("OLLAMA_FAKE_DO", "die")
	_ = killProgram(server)
	gone(t, "the server", server)
	o.ollama.check()
	if ev := ask(); ev.Type != "error" || ev.Error != "Ollama didn't start: no graphics card will have it." {
		t.Fatalf("%+v", ev)
	}
}

// Ollama's own app, opened while Chimera's own runs, tries the port every second and writes down the
// number of each try.
func TestOllamasOwnAppGetsThePort(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("the app's folder is a Mac's here")
	}
	o := newOwnOllamaApp(t)
	o.packed(t, "99.0.1", nil)
	ownDoorFresh, ownAppWait = time.Second, 3*time.Second // the app below needs about half a second
	go o.ollama.loop()
	longWait(t, "Chimera's own Ollama", o.ours)

	pid := filepath.Join(os.Getenv("HOME"), "Library", "Application Support", "Ollama", "ollama.pid")
	_ = os.MkdirAll(filepath.Dir(pid), 0o755)
	_ = os.WriteFile(pid, []byte("99999999"), 0o644)
	old := time.Now().Add(-time.Hour)
	_ = os.Chtimes(pid, old, old)
	ollamaIdle := func() { ollamaUse.last.Store(time.Now().Add(-time.Hour).UnixNano()) }
	ollamaIdle()
	o.ollama.check()
	o.b.tend()
	if !o.ours() {
		t.Fatal("it gave way to an app that was opened long before it")
	}

	// The app is opened in the middle of a reply: the reply is finished first.
	var appOpen, came atomic.Bool
	appOpen.Store(true)
	srv := standInApp(t, o, &appOpen, &came, "theirs:8b")
	ev := o.runLocalPrompt(context.Background(), submitReq{Messages: []ChatMessage{{Role: "user", Content: "slowly please"}}, NeedCtx: 100, Model: "tiny:1b"}, "", func(genEvent) {
		o.ollama.Kick()
	})
	if ev.Type != "done" || came.Load() || !o.ours() {
		t.Fatalf("a reply was cut off for the app: %+v", ev)
	}
	server, _ := o.lastPID(t)
	ollamaIdle()
	o.ollama.Kick()
	longWait(t, "the app's own Ollama to have the port", func() bool {
		st := o.ollama.State()
		return st.Status == "running" && !st.Ours && st.Version == "0.50.0"
	})
	gone(t, "Chimera's own", server)
	if o.starts() != 1 {
		t.Fatalf("Chimera's own was started %d times", o.starts())
	}

	// The app is closed: Chimera's own is back.
	appOpen.Store(false)
	(<-srv).Close()
	o.ollama.Kick()
	longWait(t, "Chimera's own again", func() bool { return o.ours() && o.starts() == 2 })

	// An app at the door that is open but never comes in is waited for a while, and not given way to twice.
	appOpen.Store(true) // it has come once (came), and doesn't again
	ollamaIdle()
	future := time.Now().Add(time.Second)
	_ = os.Chtimes(pid, future, future)
	o.ollama.Kick()
	longWait(t, "it to give way again", func() bool { return o.starts() == 3 && o.ours() })
	ollamaIdle()
	future = time.Now().Add(2 * time.Second)
	_ = os.Chtimes(pid, future, future)
	for i := 0; i < 5; i++ {
		o.ollama.Kick()
		time.Sleep(50 * time.Millisecond)
	}
	if o.starts() != 3 || !o.ours() {
		t.Fatal("it goes back and forth")
	}
}

// standInApp is Ollama's own app from when it's opened: it tries the port again and again, and once that
// is free it has its server up a moment later.
func standInApp(t *testing.T, o *ownOllamaApp, open, came *atomic.Bool, model string) chan *http.Server {
	ollamaAppRuns = func() bool { return open.Load() }
	pid := filepath.Join(os.Getenv("HOME"), "Library", "Application Support", "Ollama", "ollama.pid")
	_ = os.MkdirAll(filepath.Dir(pid), 0o755)
	stop, over := make(chan struct{}), make(chan struct{})
	srv := make(chan *http.Server, 1)
	go func() {
		defer close(over)
		for {
			select {
			case <-stop:
				return
			case <-time.After(100 * time.Millisecond):
			}
			if !open.Load() || came.Load() {
				continue
			}
			_ = os.WriteFile(pid, []byte("99999999"), 0o644)
			ln, err := net.Listen("tcp", "127.0.0.1:"+o.port)
			if err != nil {
				continue
			}
			ln.Close() // the port is free: its server is started
			time.Sleep(250 * time.Millisecond)
			if ln, err = net.Listen("tcp", "127.0.0.1:"+o.port); err != nil {
				continue
			}
			s := &http.Server{Handler: fakeOllamaAnswers("0.50.0", model)}
			came.Store(true)
			srv <- s
			go s.Serve(ln)
		}
	}()
	t.Cleanup(func() { close(stop); <-over })
	return srv
}

// A reply that begins in the very moment Chimera's own stops isn't asked of a server on its way out. It
// waits until that's gone, and goes to the one that has the port then; when none is to come, it says so.
func TestAReplyThatBeginsAsOllamaStopsIsntCutOff(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("the app's folder is a Mac's here")
	}
	start := func(t *testing.T) *ownOllamaApp {
		o := newOwnOllamaApp(t)
		o.packed(t, "99.0.1", nil)
		t.Setenv("OLLAMA_FAKE_DO", "lingers")
		go o.ollama.loop()
		longWait(t, "Chimera's own Ollama", o.ours)
		return o
	}
	ask := func(t *testing.T, o *ownOllamaApp) genEvent {
		ollamaUse.last.Store(time.Now().Add(-time.Minute).UnixNano())
		longWait(t, "it to be told to stop", func() bool {
			o.ollama.Kick()
			o.b.mu.Lock()
			defer o.b.mu.Unlock()
			return o.b.proc == nil || o.b.proc.asked
		})
		return o.runLocalPrompt(context.Background(), submitReq{Messages: []ChatMessage{{Role: "user", Content: "hello"}}, NeedCtx: 100, Model: "tiny:1b"}, "", func(genEvent) {})
	}
	t.Run("for Ollama's own app", func(t *testing.T) {
		o := start(t)
		var open, came atomic.Bool
		open.Store(true)
		srv := standInApp(t, o, &open, &came, "tiny:1b")
		ev := ask(t, o)
		if st := o.ollama.State(); ev.Type != "done" || st.Ours || st.Version != "0.50.0" || o.starts() != 1 {
			t.Fatalf("%+v\n%+v, %d starts of Chimera's own", ev, st, o.starts())
		}
		(<-srv).Close()
	})
	t.Run("switched off", func(t *testing.T) {
		o := start(t)
		o.updateConfig(func(c *Config) { c.AutoStartOllama = false })
		if ev := ask(t, o); ev.Type != "error" || ev.Error != "Ollama isn't running on this computer, and you're not in a network yet." || o.starts() != 1 {
			t.Fatalf("%+v, %d starts", ev, o.starts())
		}
	})
}

// macOS marks all of a downloaded app's files as downloaded, and may stop a program that is marked. The
// packed Ollama's own programs are checked by Chimera instead, and don't get the mark. Nothing is run here.
func TestWhatIsUnpackedIsntMarkedAsDownloaded(t *testing.T) {
	o := newOwnOllamaApp(t)
	pack := o.packed(t, "99.0.1", nil)
	if out, err := exec.Command("/usr/bin/xattr", "-w", "com.apple.quarantine", "0083;69000000;Safari;11111111-2222-3333-4444-555555555555", pack).CombinedOutput(); err != nil {
		t.Skipf("%v: %s", err, out)
	}
	if err := o.b.unpackMac(context.Background(), pack); err != nil {
		t.Fatal(err)
	}
	program := filepath.Join(o.b.ownDir(), ollamaExeName)
	for path, want := range map[string]bool{pack: true, program: false} {
		out, err := exec.Command("/usr/bin/xattr", path).CombinedOutput()
		if got := bytes.Contains(out, []byte("com.apple.quarantine")); err != nil || got != want {
			t.Errorf("%s: marked %v (%s, %v)", filepath.Base(path), got, bytes.TrimSpace(out), err)
		}
	}
}

func TestAPackedCopyThatIsntRightIsRefused(t *testing.T) {
	for name, c := range map[string]struct {
		change func(dir string)
		cut    bool
		says   string
	}{
		"a byte changed": {change: func(d string) {
			p := filepath.Join(d, "mlx_metal_v3", "libmlx.dylib")
			b, _ := os.ReadFile(p)
			b[17] ^= 1
			_ = os.WriteFile(p, b, 0o644)
		}, says: "mlx_metal_v3/libmlx.dylib isn't what it should be"},
		"a file more":  {change: func(d string) { _ = os.WriteFile(filepath.Join(d, "extra"), []byte("x"), 0o755) }, says: "extra doesn't belong in it"},
		"a file less":  {change: func(d string) { _ = os.Remove(filepath.Join(d, "licenses", "OLLAMA_LICENSE")) }, says: "3 of its 4 files are there"},
		"a link in it": {change: func(d string) { _ = os.Symlink("/etc/hosts", filepath.Join(d, "hosts")) }, says: "hosts doesn't belong in it"},
		"cut off":      {cut: true, says: "it couldn't be unpacked"},
	} {
		t.Run(name, func(t *testing.T) {
			o := newOwnOllamaApp(t)
			pack := o.packed(t, "99.0.1", c.change)
			if c.cut {
				st, _ := os.Stat(pack)
				_ = os.Truncate(pack, st.Size()/2)
			}
			o.ollama.check()
			err := o.ollama.wake(context.Background())
			if err == nil || !strings.Contains(err.Error(), c.says) {
				t.Fatalf("it says %v", err)
			}
			if o.starts() != 0 {
				t.Error("and yet it was started")
			}
			left, _ := os.ReadDir(filepath.Join(o.dataDir, "ollama"))
			if len(left) != 0 {
				t.Errorf("left behind: %v", left)
			}
			// Tried again in a moment, the page isn't told yet; after a second time it is.
			if st := o.ollama.State(); st.Status != "starting" || st.Error != "" {
				t.Errorf("after one try the page is told %+v", st)
			}
			_ = o.ollama.wake(context.Background())
			if st := o.ollama.State(); st.Status != "stopped" || !strings.Contains(st.Error, c.says) {
				t.Errorf("the page is told %+v", st)
			}
		})
	}
}

// What a crash, a full disk or a clean-up program left of it is made whole again.
func TestAnUnpackedCopyThatIsntWholeIsMadeAgain(t *testing.T) {
	o := newOwnOllamaApp(t)
	o.packed(t, "99.0.1", nil)
	dir := filepath.Join(o.dataDir, "ollama", "99.0.1")
	lib := filepath.Join(dir, "mlx_metal_v3", "libmlx.dylib")
	whole := func(why string) {
		t.Helper()
		o.ollama.check()
		if err := o.ollama.wake(context.Background()); err != nil {
			t.Fatalf("%s: %v", why, err)
		}
		if _, ok := o.b.ownReady(true); !ok {
			t.Fatalf("%s: it isn't whole", why)
		}
		p, _ := o.lastPID(t)
		interruptProgram(p)
		gone(t, "the server", p)
		waitFor(t, "its end to be noted", func() bool { return !o.b.runs() })
		o.b.mu.Lock()
		o.b.doubt = false
		o.b.mu.Unlock()
	}
	_ = os.MkdirAll(filepath.Join(o.dataDir, "ollama", ownTempPrefix+"123", "in"), 0o755) // cut off while unpacking
	whole("new")
	if left, _ := filepath.Glob(filepath.Join(o.dataDir, "ollama", ownTempPrefix+"*")); len(left) != 0 {
		t.Errorf("left behind: %v", left)
	}
	_ = os.Remove(filepath.Join(dir, ".ok")) // cut off just before the last step
	whole("no .ok")
	_ = os.Truncate(lib, 10)
	whole("a file cut short")
	_ = os.Remove(lib)
	whole("a file gone")
	ok, _ := os.ReadFile(filepath.Join(dir, ".ok"))
	_ = os.WriteFile(filepath.Join(dir, ".ok"), append([]byte("99.0.1 "+strings.Repeat("0", 64)), ok[bytes.IndexByte(ok, '\n'):]...), 0o644)
	if _, whole := o.b.ownReady(false); whole {
		t.Error("one made from another list is used")
	}
	whole("made from another list")

	// The right size and the wrong bytes shows only when it's read whole, which is after a start failed.
	b, _ := os.ReadFile(lib)
	b[3] ^= 1
	_ = os.WriteFile(lib, b, 0o644)
	if _, ok := o.b.ownReady(false); !ok {
		t.Fatal("reading it whole every time would be slow")
	}
	t.Setenv("OLLAMA_FAKE_DO", "die")
	o.ollama.check()
	if o.ollama.wake(context.Background()) == nil {
		t.Fatal("the stand-in should have died")
	}
	t.Setenv("OLLAMA_FAKE_DO", "")
	whole("wrong bytes")
}

func TestQuittingDuringAStartLeavesNothing(t *testing.T) {
	o := newOwnOllamaApp(t)
	o.packed(t, "99.0.1", nil)
	t.Setenv("OLLAMA_FAKE_DO", "slow")
	o.ollama.check()
	got := make(chan error, 1)
	go func() { got <- o.ollama.wake(context.Background()) }()
	longWait(t, "it to be starting", func() bool { return o.starts() == 1 })
	if st := o.ollama.State(); st.Status != "starting" || !st.CanStart {
		t.Errorf("the page is told %+v", st)
	}
	server, _ := o.lastPID(t)
	began := time.Now()
	o.b.stop()
	if took := time.Since(began); took > 3*time.Second {
		t.Errorf("quitting took %s", took)
	}
	if err := <-got; err == nil || err.Error() != "Ollama's start was called off" {
		t.Errorf("who waited for it hears %v", err)
	}
	gone(t, "the server", server)
	if o.b.why != "" || len(o.b.ended) != 0 {
		t.Error("that counts as a failure")
	}
}

// TestFakeChimeraWithAnOllama is no test: it's a Chimera of its own, which TestOllamaEndsWithChimera
// kills.
func TestFakeChimeraWithAnOllama(t *testing.T) {
	exe := os.Getenv("CHIMERA_FAKE_OWN_EXE")
	if exe == "" {
		t.Skip("the Chimera that another test kills")
	}
	a := NewApp(os.Getenv("CHIMERA_FAKE_DATA"), 0, 0, "")
	a.sys = SysInfo{OS: "Linux"}
	b := a.ollama.builtin
	b.pins = ollamaPins{Version: "99.0.1"}
	b.installed = func() (ollamaRuntime, bool) {
		return ollamaRuntime{Version: "99.0.2", Dir: filepath.Dir(exe), Exe: exe}, true
	}
	b.system = "linux-amd64" // where an installed one is run
	if err := a.ollama.wake(context.Background()); err != nil {
		fmt.Println("wake:", err)
		os.Exit(1)
	}
	fmt.Println("UP")
	select {}
}

func TestOllamaEndsWithChimeraHoweverThatEnds(t *testing.T) {
	o := newOwnOllamaApp(t)
	script := filepath.Join(t.TempDir(), "ollama")
	if err := os.WriteFile(script, []byte(fakeOllamaScript(t)), 0o755); err != nil {
		t.Fatal(err)
	}
	self, _ := os.Executable()
	cmd := exec.Command(self, "-test.run", "^TestFakeChimeraWithAnOllama$")
	cmd.Env = append(os.Environ(), "CHIMERA_FAKE_OWN_EXE="+script, "CHIMERA_FAKE_DATA="+t.TempDir())
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	up := make(chan string, 1)
	go func() {
		r := bufio.NewScanner(out)
		for r.Scan() {
			if strings.HasPrefix(r.Text(), "UP") || strings.HasPrefix(r.Text(), "wake:") {
				up <- r.Text()
				return
			}
		}
		up <- "it ended"
	}()
	if s := <-up; s != "UP" {
		t.Fatal(s)
	}
	server, child := o.lastPID(t)
	t.Cleanup(func() { // a watchdog that doesn't do its work leaves them, and this test shouldn't
		for _, pid := range []int{server, child} {
			if alive(pid) {
				_ = killProgram(pid)
			}
		}
	})
	if !alive(server) || !alive(child) {
		t.Fatal("the stand-in isn't up")
	}
	_ = cmd.Process.Kill() // no chance to clean up
	_ = cmd.Wait()
	gone(t, "the server of a killed Chimera", server)
	gone(t, "what that had started", child)
}

func TestANewerInstalledOllamaIsRunInstead(t *testing.T) {
	o := newOwnOllamaApp(t)
	o.packed(t, "99.0.1", nil)
	script := filepath.Join(t.TempDir(), "ollama")
	_ = os.WriteFile(script, []byte(fakeOllamaScript(t)), 0o755)
	version := "99.0.1"
	o.b.installed = func() (ollamaRuntime, bool) {
		return ollamaRuntime{Version: version, Dir: filepath.Dir(script), Exe: script}, true
	}
	for _, c := range []struct {
		version string
		own     bool
	}{{"99.0.1", true}, {"98.7.0", true}, {"99.0.2", false}, {"100.0.0", false}} {
		version = c.version
		if rt, ok := o.b.pick(false); !ok || rt.Own != c.own {
			t.Errorf("with %s installed: %+v", version, rt)
		}
	}
	o.ollama.check()
	if err := o.ollama.wake(context.Background()); err != nil {
		t.Fatal(err)
	}
	if env := o.env(t); realDir(env["CWD"]) != realDir(filepath.Dir(script)) {
		t.Errorf("it ran in %s", env["CWD"])
	}
	o.b.mu.Lock()
	if name := o.b.proc.cmd.Args[0]; name != ollamaExeName { // Ollama's own app stops others called "ollama"
		t.Errorf("it goes by %q", name)
	}
	o.b.mu.Unlock()
	if fileExists(filepath.Join(o.dataDir, "ollama", "99.0.1")) {
		t.Error("Chimera's own was unpacked for nothing")
	}
	p, _ := o.lastPID(t)
	_ = killProgram(p)
	gone(t, "it", p)
	waitFor(t, "its end to be noted", func() bool { return !o.b.runs() })

	// An installed one that won't start doesn't stand in the way of Chimera's own.
	_ = os.WriteFile(script, []byte("#!/bin/sh\necho 'Error: broken'\nexit 1\n"), 0o755)
	o.ollama.check()
	if err := o.ollama.wake(context.Background()); err == nil || err.Error() != "Ollama didn't start: broken" {
		t.Fatalf("the broken one: %v", err)
	}
	if err := o.ollama.wake(context.Background()); err != nil {
		t.Fatal(err)
	}
	if env := o.env(t); realDir(env["CWD"]) != realDir(filepath.Join(o.dataDir, "ollama", "99.0.1")) {
		t.Errorf("Chimera's own wasn't used: %s", env["CWD"])
	}
}

// ---------- a computer with no Ollama at all: Linux and Windows ----------

// rawZstd is data as a zstd stream of blocks that aren't packed at all: there's always a decoder here
// (zstd/), and not always the program that packs.
func rawZstd(data []byte) []byte {
	out := []byte{0x28, 0xB5, 0x2F, 0xFD, 0x00, 0x58} // its size not given; a window of 2 MB
	for first := true; first || len(data) > 0; first = false {
		n := min(len(data), 128<<10)
		h := uint32(n) << 3
		if n == len(data) {
			h |= 1
		}
		out = append(append(out, byte(h), byte(h>>8), byte(h>>16)), data[:n]...)
		data = data[n:]
		if h&1 == 1 {
			break
		}
	}
	return out
}

// release has the app download its Ollama from a stand-in GitHub, for Linux or Windows.
func (o *ownOllamaApp) release(t *testing.T, system string) (gh *fakeGitHub) {
	t.Helper()
	script := fakeOllamaScript(t)
	var file []byte
	name := "ollama-linux-amd64.tar.zst"
	if strings.HasPrefix(system, "windows") {
		name = "ollama-windows-amd64.zip"
		var buf bytes.Buffer
		z := zip.NewWriter(&buf)
		for n, text := range map[string]string{"ollama.exe": script, "lib/ollama/ggml-base.dll": strings.Repeat("0123456789", 30_000)} {
			h := &zip.FileHeader{Name: n, Method: zip.Store}
			h.SetMode(0o755)
			w, _ := z.CreateHeader(h)
			_, _ = io.WriteString(w, text)
		}
		z.Close()
		file = buf.Bytes()
	} else {
		var buf bytes.Buffer
		w := tar.NewWriter(&buf)
		for _, h := range []tar.Header{
			{Name: "./bin/", Typeflag: tar.TypeDir, Mode: 0o755},
			{Name: "./bin/ollama", Typeflag: tar.TypeReg, Mode: 0o755, Size: int64(len(script))},
			{Name: "./lib/ollama/libggml-base.so.0", Typeflag: tar.TypeReg, Mode: 0o644, Size: 300_000},
			{Name: "./lib/ollama/libggml-base.so", Typeflag: tar.TypeSymlink, Linkname: "libggml-base.so.0"},
		} {
			_ = w.WriteHeader(&h)
			if h.Typeflag == tar.TypeReg {
				if h.Size == int64(len(script)) {
					_, _ = io.WriteString(w, script)
				} else {
					_, _ = w.Write(bytes.Repeat([]byte("0123456789"), int(h.Size/10)))
				}
			}
		}
		w.Close()
		file = rawZstd(buf.Bytes())
	}
	gh = &fakeGitHub{file: file}
	gh.srv = httptest.NewServer(gh)
	t.Cleanup(gh.srv.Close)
	oldBase, oldWaits := githubBase, fetchWaits
	githubBase, fetchWaits = gh.srv.URL, []time.Duration{100 * time.Millisecond, time.Hour}
	t.Cleanup(func() { githubBase, fetchWaits = oldBase, oldWaits })
	o.sys = SysInfo{OS: "Linux", GPUs: []GPUInfo{{Name: "a small card", VRAMGB: 8}}}
	o.b.system = system
	o.b.pins = ollamaPins{Version: "99.0.1", Releases: map[string]pinnedFile{system: {Path: name, Size: int64(len(file)), SHA256: hexSum(file)}}}
	gh.path = "/ollama/ollama/releases/download/v99.0.1/" + name
	return gh
}

type fakeGitHub struct {
	srv   *httptest.Server
	path  string
	file  []byte
	mu    sync.Mutex
	asked []string      // each request's Range
	hold  chan struct{} // the rest of the file waits for this
	cutAt int           // the next answer is cut off after this many bytes
	wrong bool          // another file of that size
}

func (g *fakeGitHub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	g.mu.Lock()
	g.asked = append(g.asked, r.Header.Get("Range"))
	hold, cut, wrong := g.hold, g.cutAt, g.wrong
	g.cutAt = 0
	g.mu.Unlock()
	if r.URL.Path != g.path {
		http.NotFound(w, r)
		return
	}
	file := g.file
	if wrong {
		file = bytes.Repeat([]byte("x"), len(file))
	}
	from := 0
	if s, ok := strings.CutPrefix(r.Header.Get("Range"), "bytes="); ok {
		from, _ = strconv.Atoi(strings.TrimSuffix(s, "-"))
	}
	w.Header().Set("Content-Length", strconv.Itoa(len(file)-from))
	if from > 0 {
		w.WriteHeader(206)
	}
	switch {
	case cut > 0:
		_, _ = w.Write(file[from : from+cut])
		w.(http.Flusher).Flush()
		panic(http.ErrAbortHandler)
	case hold != nil:
		half := from + (len(file)-from)/2
		_, _ = w.Write(file[from:half])
		w.(http.Flusher).Flush()
		select {
		case <-hold:
		case <-r.Context().Done():
			return
		}
		_, _ = w.Write(file[half:])
	default:
		_, _ = w.Write(file[from:])
	}
}

func (g *fakeGitHub) ranges() []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return append([]string(nil), g.asked...)
}

func TestAComputerWithNoOllamaGetsOne(t *testing.T) {
	for _, system := range []string{"linux-amd64", "windows-amd64"} {
		t.Run(system, func(t *testing.T) {
			o := newOwnOllamaApp(t)
			gh := o.release(t, system)
			gh.hold = make(chan struct{})
			gh.cutAt = 1000 // the first answer breaks off: it goes on from there
			go o.ollama.loop()
			longWait(t, "the download to be half way", func() bool {
				st := o.ollama.State()
				return st.Status == "installing" && st.Getting != nil && st.Getting.What == "download" && st.Getting.Done > int64(len(gh.file))/2 && st.Getting.Total == int64(len(gh.file))
			})
			if w := strings.Join(o.workNow().words(), "; "); w != "getting Ollama ready" {
				t.Errorf("under way: %q", w)
			}
			// Whoever needs it meanwhile hears how far it is rather than waiting for all of it.
			if err := o.ollama.wake(context.Background()); err == nil || !strings.HasPrefix(err.Error(), "Getting Ollama ready: ") || !strings.HasSuffix(err.Error(), ". Try again when it's done") {
				t.Errorf("wake says %v", err)
			}
			close(gh.hold)
			longWait(t, "Chimera's own Ollama", o.ours)
			if got := gh.ranges(); len(got) != 2 || got[0] != "" || got[1] != "bytes=1000-" {
				t.Errorf("it asked for %q", got)
			}
			dir := filepath.Join(o.dataDir, "ollama")
			names := map[string]string{"linux-amd64": "bin/chimera-ollama", "windows-amd64": "chimera-ollama.exe"}
			for _, f := range []string{names[system], "OLLAMA_LICENSE", ".ok"} {
				if !fileExists(filepath.Join(dir, "99.0.1", f)) {
					t.Errorf("%s isn't there", f)
				}
			}
			if system == "linux-amd64" {
				if to, err := os.Readlink(filepath.Join(dir, "99.0.1", "lib", "ollama", "libggml-base.so")); err != nil || to != "libggml-base.so.0" {
					t.Errorf("a library's link: %q %v", to, err)
				}
				if c := o.env(t)["OLLAMA_CONTEXT_LENGTH"]; c != "" {
					t.Errorf("a computer with a small graphics card gets a window of %s", c)
				}
				o.sys.GPUs[0].VRAMGB = 24
				if n := o.b.contextLength(ollamaAppSettings{}); n != 32768 {
					t.Errorf("one with a big card gets %d", n)
				}
			}
			left, _ := filepath.Glob(filepath.Join(dir, "*ollama-*"))
			if len(left) != 0 {
				t.Errorf("the download is still there: %v", left)
			}
		})
	}
}

func TestAComputerThatHasAnOllamaIsLeftWithIt(t *testing.T) {
	o := newOwnOllamaApp(t)
	gh := o.release(t, "linux-amd64")
	o.b.anyInstalled = func() bool { return true }
	for i := 0; i < 4; i++ {
		o.ollama.check()
		o.b.tend()
	}
	if len(gh.ranges()) != 0 || o.ollama.State().GetBytes != 0 {
		t.Fatal("it's downloaded though there's one installed")
	}
	// Linux: the installed one is what Chimera starts.
	script := filepath.Join(t.TempDir(), "ollama")
	_ = os.WriteFile(script, []byte(fakeOllamaScript(t)), 0o755)
	o.b.installed = func() (ollamaRuntime, bool) {
		return ollamaRuntime{Version: "0.9.0", Dir: filepath.Dir(script), Exe: script}, true
	}
	if err := o.ollama.wake(context.Background()); err != nil || !o.ours() || o.opened.Load() != 0 {
		t.Fatalf("%v, %+v", err, o.ollama.State())
	}
}

func TestItsDownloadCanBeStopped(t *testing.T) {
	o := newOwnOllamaApp(t)
	gh := o.release(t, "linux-amd64")
	gh.hold = make(chan struct{})
	go o.ollama.loop()
	longWait(t, "the download to be under way", func() bool { g := o.ollama.State().Getting; return g != nil && g.Done > 0 })
	mux := http.NewServeMux()
	o.ollamaRoutes(mux)
	post := func(path string) (int, string) {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("POST", path, nil))
		return w.Code, strings.TrimSpace(w.Body.String())
	}
	if code, body := post("/api/ollama/stop-download"); code != 200 {
		t.Fatal(code, body)
	}
	if code, _ := post("/api/ollama/stop-download"); code != 409 {
		t.Error("stopping nothing works too")
	}
	waitFor(t, "the page to say so", func() bool { return o.ollama.State().Status == "missing" })
	st := o.ollama.State()
	if st.GetBytes != int64(len(gh.file)) || st.Error != "" || st.CanStart {
		t.Errorf("the page is told %+v", st)
	}
	asked := len(gh.ranges())
	for i := 0; i < 5; i++ {
		o.ollama.Kick()
		time.Sleep(60 * time.Millisecond)
	}
	if err := o.ollama.wake(context.Background()); err == nil || !strings.HasPrefix(err.Error(), "Ollama isn't on this computer yet, and its download was stopped") {
		t.Errorf("wake says %v", err)
	}
	if err := o.ollama.Start(time.Second, false); err == nil { // Connect
		t.Error("connecting takes the download up again")
	}
	if len(gh.ranges()) != asked {
		t.Fatal("it went on by itself")
	}
	// Asked for by hand it goes on, from what it had.
	close(gh.hold)
	if code, body := post("/api/ollama/start"); code != 200 {
		t.Fatal(code, body)
	}
	longWait(t, "Chimera's own Ollama", o.ours)
	if got := gh.ranges(); !strings.HasPrefix(got[len(got)-1], "bytes=") {
		t.Errorf("it began again from the start: %q", got)
	}
	if o.b.declined() {
		t.Error("it's still down as stopped")
	}
}

func TestADownloadThatGoesWrongIsTriedAgainLater(t *testing.T) {
	o := newOwnOllamaApp(t)
	gh := o.release(t, "linux-amd64")
	gh.wrong = true
	go o.ollama.loop()
	longWait(t, "the page to say why", func() bool {
		return o.ollama.State().Error == "Chimera couldn't download Ollama: it came out different from the published file, so it was thrown away"
	})
	if left, _ := os.ReadDir(filepath.Join(o.dataDir, "ollama")); len(left) != 0 {
		t.Errorf("the wrong file is kept: %v", left)
	}
	gh.mu.Lock()
	gh.wrong = false
	gh.mu.Unlock()
	longWait(t, "it to be tried again", o.ours)
}

func TestADownloadWithNoInternetIsSaidPlainly(t *testing.T) {
	o := newOwnOllamaApp(t)
	o.release(t, "linux-amd64").srv.Close()
	again := dlAgain
	dlAgain = time.Millisecond
	defer func() { dlAgain = again }()
	go o.ollama.loop()
	longWait(t, "the page to say why", func() bool { return o.ollama.State().Error != "" })
	if why := o.ollama.State().Error; why != "Chimera couldn't download Ollama. 127.0.0.1 can't be reached from this computer now. Try again once it's on the internet: it goes on from what it has" {
		t.Errorf("it says %q", why)
	}
}

// Connect, pressed while it's downloaded, says how far that is, until it's here.
func TestWhyConnectWaitedGoesOnceOllamaIsHere(t *testing.T) {
	o := newOwnOllamaApp(t, func(c *Config) { c.HubAddress, c.Token = "127.0.0.1:1", "in a network" })
	gh := o.release(t, "linux-amd64")
	gh.hold = make(chan struct{})
	go o.ollama.loop()
	longWait(t, "the download", func() bool { st := o.ollama.State(); return st.Getting != nil && st.Getting.Done > 0 })
	why := func() string { v, _, _, _ := o.node.view(o.running()); return v.Error }
	if err := o.node.Connect(); err == nil || why() != err.Error() || !strings.HasPrefix(err.Error(), "Getting Ollama ready: ") {
		t.Fatalf("Connect says %v, the page %q", err, why())
	}
	close(gh.hold)
	longWait(t, "Chimera's own Ollama", o.ours)
	if why() != "" {
		t.Errorf("the page still says %q", why())
	}

	// Nor does it say that there are no models once there's one.
	const none = "Ollama has no models yet. Download one under Models, then Connect."
	o.node.mu.Lock()
	o.node.lendErr = none
	o.node.mu.Unlock()
	o.ollama.mu.Lock()
	o.ollama.state.Models = nil
	o.ollama.mu.Unlock()
	o.ollama.check()
	if why() != "" {
		t.Errorf("with a model the page still says %q", why())
	}
}

// While the Ollama of a computer that lends is started again, the network hears that it lends again in a moment, so that
// what's meant for just that computer waits instead of being refused.
func TestLendingWaitsForAnOllamaOnItsWayBack(t *testing.T) {
	o := newOwnOllamaApp(t)
	o.packed(t, "99.0.1", nil)
	soon := func() bool { return o.node.says(o.config()).LendsSoon }
	o.ollama.check()
	for _, paused := range []string{"", "Ollama stopped. Lending resumes when it's back."} { // as the monitor and then the lending loop find out
		o.node.mu.Lock()
		o.node.lending, o.node.pausedReason = true, paused
		o.node.mu.Unlock()
		if st := o.ollama.State(); st.Status != "starting" || !soon() {
			t.Errorf("%s, %q: lends soon %v", st.Status, paused, soon())
		}
	}
	o.node.mu.Lock()
	o.node.lending = false
	o.node.mu.Unlock()
	if soon() {
		t.Error("it doesn't lend, and it's said to lend soon")
	}
	o.node.mu.Lock()
	o.node.lending = true
	o.node.mu.Unlock()
	o.updateConfig(func(c *Config) { c.AutoStartOllama = false })
	o.b.look()
	if soon() {
		t.Errorf("nobody starts one (%s), and it's said to lend soon", o.ollama.State().Status)
	}
}

// A step for another computer that comes just as the Ollama here has stopped has one started, as a chat here does, and
// isn't told that its model isn't shared. Where none is to be started, it's handed back with that said.
func TestAStepForAnotherComputerStartsOllama(t *testing.T) {
	o := newOwnOllamaApp(t, func(c *Config) { c.DeviceName = "Studio" })
	o.packed(t, "99.0.1", nil)
	o.sysMu.Lock()
	o.sys = roomySys
	o.sysMu.Unlock()
	h, step := newHandedBack(t), 0
	ask := func() failReq {
		step++
		return h.run(t, o.App, &Assignment{StepID: fmt.Sprint("st", step), Model: "tiny:1b", Messages: []ChatMessage{{Role: "user", Content: "hello"}}, NumCtx: 4096})
	}
	o.ollama.check()
	if err := o.ollama.wake(context.Background()); err != nil {
		t.Fatal(err)
	}
	stop := func() {
		p, _ := o.lastPID(t)
		_ = killProgram(p)
		longWait(t, "its end", func() bool { return !o.b.runs() })
		o.ollama.check()
	}
	stop()
	if f := ask(); f.Error != "" || !o.ours() || o.starts() != 2 || !slices.Contains(h.said(), "Starting Ollama…") {
		t.Errorf("handed back: %+v, %d starts, said %q", f, o.starts(), h.said())
	}
	stop()
	o.updateConfig(func(c *Config) { c.AutoStartOllama = false })
	if f := ask(); f.Error != "Studio: Ollama isn't running" || !f.Retryable {
		t.Errorf("none is to be started: %+v", f)
	}
}

// A Mac from before macOS 14 isn't sent to ollama.com for an Ollama that doesn't open there.
func TestAMacTooOldForOllamaIsToldSo(t *testing.T) {
	o := newOwnOllamaApp(t)
	macOSAtLeast(1) // it has been asked for now
	was := macOSMajor
	defer func() { macOSMajor = was }()
	for major, want := range map[int]string{13: "Ollama needs macOS 14 or newer, and this Mac has macOS 13", 14: "", 26: ""} {
		o.b.system, macOSMajor = "darwin-arm64", major
		if o.ollama.check(); o.ollama.State().Status != "missing" || o.ollama.State().Error != want {
			t.Errorf("macOS %d: %+v", major, o.ollama.State())
		}
	}
}

func TestADownloadNeedsRoom(t *testing.T) {
	o := newOwnOllamaApp(t)
	gh := o.release(t, "linux-amd64")
	old := freeBytesAt
	defer func() { freeBytesAt = old }()
	freeBytesAt = func(string) int64 { return 3_200_000_000 }
	o.ollama.check()
	err := o.ollama.wake(context.Background())
	if err == nil || err.Error() != "Chimera couldn't download Ollama: it needs about 6.0 GB of free space here, and this computer has 3.2 GB" {
		t.Errorf("it says %v", err)
	}
	if len(gh.ranges()) != 0 {
		t.Error("and downloads it anyway")
	}
}

func TestAnArchiveStaysInItsFolder(t *testing.T) {
	type entry struct {
		h    tar.Header
		text string
	}
	file := func(name, text string) entry {
		return entry{tar.Header{Name: name, Typeflag: tar.TypeReg, Mode: 0o644, Size: int64(len(text))}, text}
	}
	link := func(name, to string) entry {
		return entry{tar.Header{Name: name, Typeflag: tar.TypeSymlink, Linkname: to}, ""}
	}
	pack := func(es ...entry) io.Reader {
		var buf bytes.Buffer
		w := tar.NewWriter(&buf)
		for _, e := range es {
			_ = w.WriteHeader(&e.h)
			_, _ = io.WriteString(w, e.text)
		}
		w.Close()
		return &buf
	}
	good := t.TempDir()
	if err := untarWhole(context.Background(), pack(file("a/b", "one"), link("a/c", "../a/b"), link("d", "a"), entry{tar.Header{Name: "e", Typeflag: tar.TypeLink, Linkname: "a/b"}, ""}), good, 1000); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"a/b", "a/c", "d/b", "e"} {
		if b, _ := os.ReadFile(filepath.Join(good, p)); string(b) != "one" {
			t.Errorf("%s holds %q", p, b)
		}
	}
	for name, es := range map[string][]entry{
		"a step up":                  {file("../out", "x")},
		"a step up inside":           {file("a/../../out", "x")},
		"from the top":               {file("/tmp/out", "x")},
		"a Windows path":             {file(`..\out`, "x")},
		"a drive":                    {file("C:out", "x")},
		"a link out":                 {link("a", "../out")},
		"a link to the top":          {link("a", "/etc")},
		"through a link of its own":  {link("a", ".."), file("a/out", "x")},
		"a hard link out":            {{tar.Header{Name: "a", Typeflag: tar.TypeLink, Linkname: "../out"}, ""}},
		"a hard link to nothing":     {{tar.Header{Name: "a", Typeflag: tar.TypeLink, Linkname: "b"}, ""}},
		"a device":                   {{tar.Header{Name: "a", Typeflag: tar.TypeChar}, ""}},
		"the same file twice":        {file("a", "x"), file("a", "y")},
		"more than it should unpack": {file("a", strings.Repeat("x", 600)), file("b", strings.Repeat("x", 600))},
	} {
		dir := filepath.Join(t.TempDir(), "in")
		_ = os.Mkdir(dir, 0o755)
		if err := untarWhole(context.Background(), pack(es...), dir, 1000); err == nil {
			t.Errorf("%s: taken", name)
		}
		if fileExists(filepath.Join(filepath.Dir(dir), "out")) {
			t.Errorf("%s: written outside", name)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := untarWhole(ctx, pack(file("a", "x")), t.TempDir(), 1000); !errors.Is(err, context.Canceled) {
		t.Errorf("called off: %v", err)
	}
}

// ---------- the models ----------

// What the person set in Ollama's own app holds for Chimera's own too: where the models are, and the
// window.
func TestOllamasOwnAppSettingsAreKept(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("read on a Mac")
	}
	o := newOwnOllamaApp(t)
	o.packed(t, "99.0.1", nil)
	store := filepath.Join(t.TempDir(), "my models | here")
	_ = os.MkdirAll(store, 0o755)
	db := filepath.Join(os.Getenv("HOME"), "Library", "Application Support", "Ollama", "db.sqlite")
	_ = os.MkdirAll(filepath.Dir(db), 0o755)
	set := func(models string, window int) {
		t.Helper()
		_ = os.Remove(db)
		cmd := exec.Command("/usr/bin/sqlite3", db, "CREATE TABLE settings (id INTEGER PRIMARY KEY, models TEXT NOT NULL DEFAULT '', context_length INTEGER NOT NULL DEFAULT 0);"+
			fmt.Sprintf("INSERT INTO settings (models, context_length) VALUES ('%s', %d);", models, window))
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
	}
	envOf := func() map[string]string {
		m := map[string]string{}
		for _, kv := range o.b.env() {
			k, v, _ := strings.Cut(kv, "=")
			m[k] = v
		}
		return m
	}
	set(store, 131072)
	if env := envOf(); env["OLLAMA_MODELS"] != store || env["OLLAMA_CONTEXT_LENGTH"] != "131072" {
		t.Errorf("%q, %q", env["OLLAMA_MODELS"], env["OLLAMA_CONTEXT_LENGTH"])
	}
	if dirs := ollamaModelDirs(); dirs[0] != store {
		t.Errorf("Chimera looks for models in %v", dirs)
	}
	set("/no/such/folder", 0) // a drive that isn't there: the usual folder, as the app does
	if env := envOf(); env["OLLAMA_MODELS"] != "" || env["OLLAMA_CONTEXT_LENGTH"] != "32768" {
		t.Errorf("%q, %q", env["OLLAMA_MODELS"], env["OLLAMA_CONTEXT_LENGTH"])
	}
	_ = os.WriteFile(db, []byte("not a database"), 0o644)
	if s := readOllamaAppSettings(); s != (ollamaAppSettings{}) {
		t.Errorf("a file that isn't one gives %+v", s)
	}
	t.Setenv("OLLAMA_CONTEXT_LENGTH", "4096")
	if env := envOf(); env["OLLAMA_CONTEXT_LENGTH"] != "4096" {
		t.Errorf("the person's own window: %q", env["OLLAMA_CONTEXT_LENGTH"])
	}
}

// ---------- at rest ----------

func TestOllamaIsLookedAtLessWhenNothingHappens(t *testing.T) {
	o := newOwnOllamaApp(t)
	idle := func() { ollamaUse.last.Store(time.Now().Add(-time.Hour).UnixNano()) }
	idle()
	if d := o.ollama.nextLook(); d != lookWhenBusy {
		t.Errorf("none answers: %s", d)
	}
	o.b.downAt = time.Now().Add(-time.Hour)
	if d := o.ollama.nextLook(); d != lookWhenUnseen {
		t.Errorf("none has answered for an hour, and nobody looks: %s", d)
	}
	page := o.subscribe()
	if d := o.ollama.nextLook(); d != lookWhenBusy {
		t.Errorf("none has answered for an hour, and someone may be opening it: %s", d)
	}
	o.unsubscribe(page)
	<-o.ollama.kick // the page's
	srv := httptest.NewServer(fakeOllamaAnswers("0.40.21", "tiny:1b"))
	defer srv.Close()
	o.ollama.SetURL(srv.URL)
	o.ollama.check()
	if d := o.ollama.nextLook(); d != lookWhenUnseen {
		t.Errorf("nobody looks, nothing happens: %s", d)
	}
	<-o.ollama.kick // SetURL's
	ch := o.subscribe()
	select {
	case <-o.ollama.kick:
	default:
		t.Error("a page that opens doesn't have it looked at")
	}
	if d := o.ollama.nextLook(); d != lookWhenIdle {
		t.Errorf("a page is open: %s", d)
	}
	o.unsubscribe(ch) // its window is put away: the page rests, still counted as open (live.go)
	o.windows.Store(1)
	if d := o.ollama.nextLook(); d != lookWhenUnseen {
		t.Errorf("its window is put away: %s", d)
	}
	o.windows.Store(0)

	// Being used is what counts: from a request's start until its answer is read or closed.
	c := o.ollama.Client()
	if _, err := c.Tags(context.Background()); err != nil || ollamaIdleFor() < time.Minute {
		t.Errorf("asking what's there counts as using it (%v)", err)
	}
	during := time.Duration(-1)
	_, err := c.ChatStream(context.Background(), "tiny:1b", []ChatMessage{{Role: "user", Content: "slowly"}}, nil, nil, func(string, string) {
		during = max(during, ollamaIdleFor())
	})
	if err != nil || during != 0 {
		t.Errorf("a reply being written: idle for %s (%v)", during, err)
	}
	if n := ollamaUse.now.Load(); n != 0 {
		t.Errorf("%d requests still counted", n)
	}
	if d := o.ollama.nextLook(); d != lookWhenBusy {
		t.Errorf("just used: %s", d)
	}
	ctx, cancel := context.WithCancel(context.Background())
	_, err = c.ChatStream(ctx, "tiny:1b", []ChatMessage{{Role: "user", Content: "slowly"}}, nil, nil, func(string, string) { cancel() })
	if err == nil {
		t.Error("a reply that was stopped")
	}
	srv.CloseClientConnections()
	srv.Close()
	_, _ = c.ChatPlain(context.Background(), "tiny:1b", nil, nil) // nobody answers
	waitFor(t, "nothing to be counted", func() bool { return ollamaUse.now.Load() == 0 })
}

func TestItsLogIsKeptShort(t *testing.T) {
	o := newOwnOllamaApp(t)
	oldMax, oldKeep := ownLogMax, ownLogKeep
	ownLogMax, ownLogKeep = 10_000, 1_000
	defer func() { ownLogMax, ownLogKeep = oldMax, oldKeep }()
	_ = os.MkdirAll(o.b.root, 0o755)
	f, err := os.OpenFile(o.b.logPath(), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	held, err := os.Open(o.b.logPath()) // one it can't be cut through, as the server's own on Windows
	if err != nil {
		t.Fatal(err)
	}
	defer held.Close()
	p := &ownServer{log: held}
	fmt.Fprint(f, strings.Repeat("[GIN] | 200 | GET /api/version\n", 100))
	o.b.trimLog(p)
	if st, _ := f.Stat(); st.Size() != 3100 {
		t.Fatalf("a short log was cut to %d", st.Size())
	}
	fmt.Fprint(f, strings.Repeat("[GIN] | 200 | GET /api/version\n", 400)+"the last line\n")
	o.b.trimLog(p)
	if st, _ := f.Stat(); st.Size() < 10_000 {
		t.Fatal("it's looked at more than once a minute")
	}
	p.lookAt, p.up = time.Time{}, true
	o.b.proc = p
	o.b.tend() // as after each look
	o.b.proc = nil
	fmt.Fprint(f, "written after\n")
	now, _ := os.ReadFile(o.b.logPath())
	before, _ := os.ReadFile(o.b.logPath() + ".1")
	if string(now) != "written after\n" || len(before) != 1000 || !strings.HasSuffix(string(before), "the last line\n") {
		t.Fatalf("now %q, and %d bytes before it", now, len(before))
	}
}

func TestOlderCopiesGoOnceTheNewOneAnswers(t *testing.T) {
	o := newOwnOllamaApp(t)
	o.packed(t, "99.0.1", nil)
	root := filepath.Join(o.dataDir, "ollama")
	mine := map[string]bool{ // what's there before, and whether it stays
		"99.0.0/.ok": false, "98.1.0/.ok": false, "98.1.0-ollama-linux-amd64.tar.zst.incomplete": false,
		"97.0.0/notes.txt": true, "models/.ok": true, "notes.txt": true, "98.1.0-notes.txt": true,
	}
	for f := range mine {
		_ = os.MkdirAll(filepath.Dir(filepath.Join(root, f)), 0o755)
		_ = os.WriteFile(filepath.Join(root, f), []byte("x"), 0o644)
	}
	t.Setenv("OLLAMA_FAKE_DO", "die")
	o.ollama.check()
	_ = o.ollama.wake(context.Background())
	if !fileExists(filepath.Join(root, "99.0.0", ".ok")) {
		t.Fatal("the version before went before the new one answered")
	}
	t.Setenv("OLLAMA_FAKE_DO", "")
	if err := o.ollama.wake(context.Background()); err != nil {
		t.Fatal(err)
	}
	for f, stays := range mine {
		if fileExists(filepath.Join(root, f)) != stays {
			t.Errorf("%s: stays is %v", f, stays)
		}
	}
}

func TestSizesOfDownloadsInWords(t *testing.T) {
	for n, want := range map[int64]string{0: "0 MB", 640_300_000: "640 MB", 999_400_000: "999 MB", 1_000_000_000: "1.0 GB", 1_678_084_821: "1.7 GB"} {
		if got := decimalBytes(n); got != want {
			t.Errorf("%d: %s, want %s", n, got, want)
		}
	}
	g := &ollamaGetting{What: "download", Done: 640_300_000, Total: 1_678_084_821}
	if g.words() != "Getting Ollama ready: 640 MB of 1.7 GB" {
		t.Error(g.words())
	}
	g.What = "unpack"
	if g.words() != "Getting Ollama ready" {
		t.Error(g.words())
	}
	b, _ := json.Marshal(OllamaState{Status: "running"})
	for _, k := range []string{"ours", "can_start", "getting", "get_bytes"} {
		if bytes.Contains(b, []byte(k)) {
			t.Errorf("the page is told of %s when there's nothing to say", k)
		}
	}
}

func TestThePageSaysHowOllamaIs(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("no Node to run the page's code with")
	}
	out, err := exec.Command(node, "testdata/web_ollama_test.js").CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	t.Log(strings.TrimSpace(string(out)))
}

// Chimera's own Ollama starts with Chimera, so its models aren't there yet when the page opens. The page
// is given those of the last time meanwhile, and a message sent already waits, on the model it was sent
// to and with the thinking that was chosen.
func TestAChatRightAfterChimeraOpensKeepsItsModel(t *testing.T) {
	first := newOwnOllamaApp(t)
	first.packed(t, "99.0.1", nil)
	first.sys = SysInfo{OS: "macOS", RAMGB: 64}
	if st := first.ollama.State(); len(st.Known) != 0 {
		t.Fatalf("before it was ever seen: %+v", st)
	}
	if err := first.ollama.Start(time.Second, false); err != nil {
		t.Fatal(err)
	}
	if st := first.ollama.State(); len(st.Known) != 0 || len(st.Models) != 1 {
		t.Fatalf("while it runs, only what it has now counts: %+v", st)
	}
	saved, err := os.ReadFile(filepath.Join(first.dataDir, "ollama-models.json"))
	if err != nil || !strings.Contains(string(saved), "tiny:1b") {
		t.Fatalf("kept for the next time: %s %v", saved, err)
	}

	t.Setenv("OLLAMA_FAKE_DO", "slow")
	o := first.again(t)
	o.sys = SysInfo{OS: "macOS", RAMGB: 64}
	o.ollama.check()
	st := o.buildState().Ollama
	if st.Status != "starting" || len(st.Models) != 0 || len(st.Known) != 1 || st.Known[0].Name != "tiny:1b" || !st.Known[0].HasCap("thinking") || st.Known[0].CtxMax == 0 || st.Known[0].Loaded {
		t.Fatalf("the page is told %+v", st)
	}
	starts := o.starts()
	pic := uploader(t, o.App)("sky.png", pngOf(t, image.NewRGBA(image.Rect(0, 0, 64, 48))))
	gen, err := o.gens.Start(chatReq{Message: "What colour is the sky?", Model: "tiny:1b", Here: true, Thinking: "high", NoWeb: true, Attachments: []chatAttachment{pic}})
	if err != nil {
		t.Fatal(err)
	}
	var said []string
	replay, ch := gen.Subscribe()
	for _, ev := range replay {
		said = append(said, ev.Type+": "+ev.Reason)
	}
	for ev := range ch {
		said = append(said, ev.Type+": "+ev.Reason)
	}
	waitSaved(t, o.App, gen)
	if o.starts() != starts+1 || !strings.Contains(strings.Join(said, "\n"), "status: Starting Ollama…") {
		t.Fatalf("%d starts, and the reply's page heard %q", o.starts()-starts, said)
	}
	sess, err := o.sessions.Get(gen.sessionID)
	if err != nil || len(sess.Messages) != 2 || sess.Messages[1].Content != "hello " || sess.Messages[1].Model != "tiny:1b" || sess.Messages[1].ThinkLevel != "high" || sess.Messages[1].Note != "" || !sess.Messages[1].Local {
		t.Fatalf("the chat: %+v %v", sess, err)
	}
	var asked struct {
		Model    string
		Think    any
		Messages []struct{ Images []string }
	}
	b, _ := os.ReadFile(filepath.Join(o.fake, "asked"))
	if err := json.Unmarshal(b, &asked); err != nil || asked.Model != "tiny:1b" || asked.Think != "high" || len(asked.Messages) == 0 || len(asked.Messages[len(asked.Messages)-1].Images) != 1 {
		t.Fatalf("its model was asked %.900s (%v)", b, err)
	}
	if st := o.ollama.State(); len(st.Known) != 0 || !st.Ours {
		t.Errorf("once it runs: %+v", st)
	}

	// Of another computer's Ollama, or one given with --ollama, nothing is kept: it says nothing about
	// what Chimera's own will have.
	for name, given := range map[string]bool{"another address": false, "--ollama": true} {
		if o.ollamaOverride = ""; given {
			o.ollamaOverride = "http://127.0.0.1:" + o.port // even at the usual address: a test's, say
			o.ollama.SetURL(o.ollamaOverride)
		} else {
			o.ollama.SetURL("http://192.0.2.7:11434")
		}
		o.ollama.remember([]ModelInfo{{Name: "theirs:70b"}})
		if b, _ := os.ReadFile(filepath.Join(o.dataDir, "ollama-models.json")); strings.Contains(string(b), "theirs") {
			t.Errorf("%s: %s", name, b)
		}
	}
}

// So does a message in a chat that has its tools on: it goes with them, files of any kind may go with it, and the page
// keeps the switch meanwhile. When there's no Ollama after all, or the model isn't in it any more, the reply says so.
func TestAChatWithToolsRightAfterChimeraOpensKeepsThem(t *testing.T) {
	o := newOwnOllamaApp(t)
	o.packed(t, "99.0.1", nil)
	o.sys = SysInfo{OS: "macOS", RAMGB: 64}
	t.Setenv("OLLAMA_FAKE_TOOLS", "1")
	if err := o.ollama.Start(time.Second, false); err != nil {
		t.Fatal(err)
	}
	folder := chatFolderWith(t, nil)
	again := func(do, model, tools string) {
		t.Setenv("OLLAMA_FAKE_DO", do)
		t.Setenv("OLLAMA_FAKE_MODEL", model)
		t.Setenv("OLLAMA_FAKE_TOOLS", tools)
		o = o.again(t)
		o.sys = SysInfo{OS: "macOS", RAMGB: 64}
		o.ollama.check()
	}
	ask := func(req chatReq) (SessionMessage, []string) {
		t.Helper()
		gen, err := o.gens.Start(req)
		if err != nil {
			t.Fatal(err)
		}
		var said []string
		replay, ch := gen.Subscribe()
		for _, ev := range replay {
			said = append(said, ev.Type+": "+ev.Reason)
		}
		for ev := range ch {
			said = append(said, ev.Type+": "+ev.Reason)
		}
		waitSaved(t, o.App, gen)
		sess, err := o.sessions.Get(gen.sessionID)
		if err != nil {
			t.Fatal(err)
		}
		return sess.Messages[len(sess.Messages)-1], said
	}

	for name, model := range map[string]string{"by its name": "tiny:1b", "Best available": ""} {
		again("slow", "", "1")
		if st := o.buildState(); st.Ollama.Status != "starting" || st.OllamaTools == nil || st.OllamaTools.Best != "tiny:1b" || st.OllamaTools.Models["tiny:1b"].Window != 32768 {
			t.Fatalf("%s: the page is told %s, %+v", name, st.Ollama.Status, st.OllamaTools)
		}
		mux, rr := http.NewServeMux(), httptest.NewRecorder()
		o.ollamaToolRoutes(mux)
		mux.ServeHTTP(rr, httptest.NewRequest("POST", "/api/tools/suggest", strings.NewReader(`{"text":"what's the biggest file in my downloads?"}`)))
		if s := rr.Body.String(); !strings.Contains(s, `"offer":true`) {
			t.Errorf("%s: the switch isn't offered meanwhile: %d %s", name, rr.Code, s)
		}
		csv := uploader(t, o.App)("costs.csv", []byte("rent,900\nfood,400\n"))
		reply, said := ask(chatReq{Message: "What's in it?", Model: model, Here: model != "", ToolsOn: true, Folder: folder, NoWeb: true, Attachments: []chatAttachment{csv}})
		asked, _ := os.ReadFile(filepath.Join(o.fake, "asked"))
		if !strings.Contains(strings.Join(said, "\n"), "status: Starting Ollama…") || reply.Status != "" || !strings.HasPrefix(reply.Content, "hello") || reply.Model != "tiny:1b" {
			t.Errorf("%s: %q, and the reply %s", name, said, mustJSON(reply))
		}
		if !strings.Contains(string(asked), `"name":"list_files"`) || !strings.Contains(string(asked), "costs.csv") {
			t.Errorf("%s: its model was asked %.1500s", name, asked)
		}
	}

	os.Remove(filepath.Join(o.fake, "asked"))
	for _, c := range []struct{ name, do, model, tools, want string }{
		{"it doesn't start", "die", "", "1", "Ollama didn't start: "},
		{"the model is gone", "slow", "other:1b", "1", "tiny:1b isn't in Ollama on this computer any more: pick another model."},
		{"it can't use tools any more", "slow", "", "", "tiny:1b can't use tools."},
	} {
		again("", "", "1") // so it's known as it was
		if err := o.ollama.Start(time.Second, false); err != nil {
			t.Fatal(err)
		}
		again(c.do, c.model, c.tools)
		reply, _ := ask(chatReq{Message: "What's in the folder?", Model: "tiny:1b", Here: true, ToolsOn: true, Folder: folder, NoWeb: true})
		if reply.Status != "error" || !strings.HasPrefix(reply.Error, c.want) {
			t.Errorf("%s: %q %q", c.name, reply.Status, reply.Error)
		}
		// So it does when that's seen only once the reply has waited longer for Ollama.
		if ev := o.engines.ollamaUp(context.Background(), EngineSpec{Name: "tiny:1b", Ollama: &ollamaChatRun{Model: "tiny:1b"}}, func(string) {}); ev == nil || !strings.HasPrefix(ev.Error, c.want) {
			t.Errorf("%s, later: %+v", c.name, ev)
		}
	}
	if b, err := os.ReadFile(filepath.Join(o.fake, "asked")); err == nil {
		t.Errorf("a model was asked all the same: %.300s", b)
	}
}

// What can go on without Ollama waits only for one that's really about to be up.
func TestOnlyAnOllamaThatsComingIsWaitedFor(t *testing.T) {
	o := newOwnOllamaApp(t)
	o.packed(t, "99.0.1", nil)
	var said []string
	soon := func() time.Duration {
		said = nil
		began := time.Now()
		o.ollama.soon(context.Background(), func(s string) { said = append(said, s) })
		return time.Since(began)
	}
	quiet := func(why string) {
		t.Helper()
		starts := o.starts()
		if took := soon(); took > time.Second || len(said) != 0 || o.starts() != starts {
			t.Errorf("%s: waited %s, said %q, %d starts", why, took, said, o.starts()-starts)
		}
	}
	o.updateConfig(func(c *Config) { c.AutoStartOllama = false })
	quiet("switched off")
	o.updateConfig(func(c *Config) { c.AutoStartOllama = true })
	// It dies again and again: the first two are taken for bad luck, then nobody waits for it.
	t.Setenv("OLLAMA_FAKE_DO", "die")
	ownWaits = []time.Duration{time.Millisecond, time.Hour}
	soon()
	if len(said) != 1 || o.starts() != 1 {
		t.Fatalf("one about to be started: said %q, %d starts", said, o.starts())
	}
	soon()
	quiet("failed twice")
	t.Setenv("OLLAMA_FAKE_DO", "")
	if err := o.ollama.wake(context.Background()); err != nil {
		t.Fatalf("what needs one still gets it: %v", err)
	}
	quiet("running")

	// A download isn't waited for either.
	n := newOwnOllamaApp(t)
	gh := n.release(t, "linux-amd64")
	gh.hold = make(chan struct{})
	defer close(gh.hold)
	began := time.Now()
	n.ollama.soon(context.Background(), func(s string) { t.Errorf("a download: %q", s) })
	if time.Since(began) > time.Second {
		t.Errorf("a download was waited for: %s", time.Since(began))
	}
}

// Documents indexed as Chimera opens: without Ollama they would have been read again with no numbers,
// and searched by their words alone from then on.
func TestIndexingDocumentsStartsOllama(t *testing.T) {
	o := newOwnOllamaApp(t)
	o.packed(t, "99.0.1", nil)
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{"notes.md": "# Pins\n\nGrease the pins every ten hours of work.\n"})
	if _, err := o.docs.Add("Machines", []string{dir}); err != nil {
		t.Fatal(err)
	}
	if job := waitIndexed(t, o.App); job.Phase != "done" || job.Error != "" {
		t.Fatalf("the job: %+v", job)
	}
	if !o.running() || o.starts() != 1 {
		t.Errorf("Ollama wasn't up for it: %+v, %d starts", o.ollama.State(), o.starts())
	}
}
