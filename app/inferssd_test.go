//go:build !windows

package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"image/color"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

// ---------- a stand-in for the program ----------

// fakeModel is a stand-in's model file, or what lies beside a real one (<its name>.fake): what the program is to
// do with it, as JSON.
type fakeModel struct {
	Measure int    `json:"measure,omitempty"` // how long measuring the computer takes, in milliseconds
	Draft   int    `json:"draft,omitempty"`   // and trying its draft head
	Says    string `json:"says,omitempty"`    // it writes this and ends, before it's ready
	Later   string `json:"later,omitempty"`   // or this, once it has been ready for a moment
	Server  string `json:"server,omitempty"`  // and this into its server's own log
	Refuses string `json:"refuses,omitempty"` // its server is up, and says this to every message
	Facts   string `json:"facts,omitempty"`   // what it says of its headers
	Leaves  string `json:"leaves,omitempty"`  // a program of its own, begun like this, stays when it ends and holds its lock on
}

func writeFakeModel(t *testing.T, file string, m fakeModel) string {
	t.Helper()
	b, _ := json.Marshal(m)
	if err := os.WriteFile(file, b, 0o644); err != nil {
		t.Fatal(err)
	}
	return file
}

// TestFakeInferSSD is the program's stand-in: the scripts in the pack the tests make run this test binary as it.
func TestFakeInferSSD(t *testing.T) {
	args := flag.Args()
	if len(args) < 2 || args[0] != "fake-inferssd" {
		t.Skip("only runs as InferSSD for the other tests")
	}
	args = args[1:]
	home, run := os.Getenv("HOME"), os.Getenv("INFERSSD_HOME")
	opt := func(name string) string {
		if i := slices.Index(args, name); i >= 0 && i+1 < len(args) {
			return args[i+1]
		}
		return ""
	}
	say := func(f string, a ...any) { fmt.Fprintf(os.Stderr, f+"\n", a...) }
	lock := func(file string) *os.File {
		_ = os.MkdirAll(filepath.Dir(file), 0o755)
		f, err := os.OpenFile(file, os.O_CREATE|os.O_RDWR, 0o600)
		if err != nil || syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) != nil {
			return nil
		}
		return f
	}
	note := func(name, line string) { // what it was asked, for the test to read
		f, err := os.OpenFile(filepath.Join(filepath.Dir(home), name), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
		if err == nil {
			fmt.Fprintln(f, line)
			f.Close()
		}
	}
	var m fakeModel
	first := firstOf(opt("-m"), opt("--model"), opt("--ssd-model-facts"))
	b, err := os.ReadFile(first + ".fake")
	if err != nil {
		b, _ = os.ReadFile(first)
	}
	_ = json.Unmarshal(b, &m)
	machine := filepath.Join(home, "Library", "Application Support", "inferssd", "machine.json")
	switch args[0] {
	case "--ssd-model-facts":
		if m.Facts == "" {
			say("error: %s: llama_model_loader: failed to load model from %s", args[1], args[1])
			os.Exit(1)
		}
		fmt.Println(m.Facts)
		os.Exit(0)
	case "profile":
		note("profiles.txt", strings.Join(args, " "))
		if slices.Contains(args, "--show") {
			if !fileExists(machine) {
				say("inferssd: error: no machine profile")
				os.Exit(2)
			}
			fmt.Println(`{"profile":"x","machine":{"models_drive":{"model":"A drive","read_Bps":13500000000}},"estimates":[]}`)
			os.Exit(0)
		}
		held := lock(machine + ".lock")
		if held == nil {
			say("inferssd: error: another inferssd profile holds it")
			os.Exit(2)
		}
		end := make(chan os.Signal, 1)
		signal.Notify(end, os.Interrupt)
		select {
		case <-end:
			note("profiles.txt", "interrupted")
			os.Exit(130)
		case <-time.After(time.Duration(m.Measure) * time.Millisecond):
		}
		_ = os.WriteFile(machine, []byte("{}"), 0o644)
		note("profiles.txt", "done")
		runtime.KeepAlive(held)
		os.Exit(0)
	}
	// serve
	held := lock(filepath.Join(run, "state", "runtime.lock"))
	if held == nil {
		say("inferssd: the device lock %s is held by another owned launch", filepath.Join(run, "state", "runtime.lock"))
		os.Exit(2)
	}
	note("serves.txt", strings.Join(args, " ")+" | HOME="+home+" INFERSSD_HOME="+run)
	say("Starting API at http://127.0.0.1:%s/v1", opt("--port"))
	measuring := lock(machine + ".lock")
	if !fileExists(machine) {
		say("inferssd launch: measuring this machine before its first launch")
		say("inferssd launch: later launches reuse %s", machine)
		say("inferssd launch: CPU probe: ggml compute and DRAM read with 1,2,4 threads")
		time.Sleep(time.Duration(m.Measure) * time.Millisecond)
		_ = os.WriteFile(machine, []byte("{}"), 0o644)
	}
	if measuring != nil {
		measuring.Close()
	}
	if m.Draft > 0 {
		say("inferssd launch: measuring the model's decode steps with its draft head; later launches reuse the measurement")
		time.Sleep(time.Duration(m.Draft) * time.Millisecond)
	}
	id := hex.EncodeToString(fmt.Appendf(nil, "%016d", time.Now().UnixNano()%1e16))
	dir := filepath.Join(run, "state", "runs", id)
	_ = os.MkdirAll(dir, 0o755)
	_ = os.WriteFile(filepath.Join(run, "state", "policy-"+id+".json"), []byte("{}"), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "server.log"), []byte(m.Server+"\n"), 0o644)
	fmt.Printf("{\"settings\": %q, \"telemetry\": \"\"}\n", filepath.Join(dir, "settings.ssd"))
	if proj := os.Getenv("LLAMA_ARG_MMPROJ"); strings.HasSuffix(proj, "-wrong.gguf") {
		log := "clip_init: unknown projector type: eye\nmtmd_init_from_file: error\nsrv load_model: failed to load multimodal model, '" + proj + "'\nmain: exiting due to model loading error"
		_ = os.WriteFile(filepath.Join(dir, "server.log"), []byte(log+"\n"), 0o644)
		say("inferssd: owned native execution failed: server exited before a requested stop; see %s\nLast lines of server.log:\n%s", dir, log)
		os.Exit(2)
	}
	if m.Says != "" {
		say("%s", m.Says)
		os.Exit(2)
	}
	if m.Refuses != "" {
		_ = http.ListenAndServe("127.0.0.1:"+opt("--port"), http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if strings.HasPrefix(r.URL.Path, "/v1/") {
				http.Error(w, m.Refuses, 400)
			}
		}))
		os.Exit(1)
	}
	if m.Later != "" {
		time.AfterFunc(1500*time.Millisecond, func() { say("%s", m.Later); os.Exit(2) })
		flag.CommandLine = flag.NewFlagSet("", flag.ContinueOnError)
		_ = flag.CommandLine.Parse([]string{"fake-engine", opt("--port"), opt("-m") + ".requests"})
		TestFakeEngineServer(t)
		return
	}
	if m.Leaves != "" {
		stays := exec.Command(os.Args[0])
		stays.Args = append([]string{filepath.Join(filepath.Dir(filepath.Dir(run)), "python3"), "-test.run=^TestFakeLeftover$", "--", "fake-leftover", held.Name() + ".left"}, append(strings.Fields(m.Leaves), filepath.Join(dir, "runtime.json"))...)
		stays.ExtraFiles, stays.SysProcAttr = []*os.File{held}, &syscall.SysProcAttr{Setsid: true}
		if err := stays.Start(); err != nil {
			say("%v", err)
			os.Exit(1)
		}
	}
	// The engine the other tests have takes its place, and with it the lock.
	_, _, _ = syscall.Syscall(syscall.SYS_FCNTL, held.Fd(), syscall.F_SETFD, 0)
	err = syscall.Exec(os.Args[0], []string{os.Args[0], "-test.run=^TestFakeEngineServer$", "--", "fake-engine", opt("--port"), opt("-m") + ".requests", opt("--context")}, os.Environ())
	say("exec: %v", err)
	os.Exit(1)
}

// fakePack packs a stand-in for InferSSD as packaging/inferssd.sh does the real one, and says what pins it.
func fakePack(t *testing.T, dir, version, extra string) ssdPins {
	t.Helper()
	if runtime.GOOS != "darwin" {
		t.Skip("the packed file is a Mac's")
	}
	in := t.TempDir()
	script := "#!/bin/sh\nexec " + quoteWord(os.Args[0]) + " -test.run='^TestFakeInferSSD$' -- fake-inferssd \"$@\"\n"
	files := map[string]string{"bin/" + ssdStarter: script, "bin/" + ssdServerName: script, "python/lib/some thing.py": "x = 1\n", "licenses/LICENSE": extra}
	var names []string
	for name := range files {
		names = append(names, name)
	}
	sort.Strings(names)
	list, pins := "", ssdPins{Version: version, MacOS: 15, Files: len(files)}
	for _, name := range names {
		p := filepath.Join(in, filepath.FromSlash(name))
		mode := os.FileMode(0o644)
		if strings.HasPrefix(name, "bin/") {
			mode = 0o755
		}
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(files[name]), mode); err != nil {
			t.Fatal(err)
		}
		sum := sha256.Sum256([]byte(files[name]))
		list += fmt.Sprintf("%x %d %o %s\n", sum, len(files[name]), mode, name)
		pins.Bytes += int64(len(files[name]))
	}
	sum := sha256.Sum256([]byte(list))
	pins.List = hex.EncodeToString(sum[:])
	if err := os.WriteFile(filepath.Join(in, ssdListName), []byte(list), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("/usr/bin/tar", "-cJf", filepath.Join(dir, pins.packName()), "-C", in, ssdListName, "bin", "python", "licenses").CombinedOutput(); err != nil {
		t.Fatalf("tar: %v %s", err, out)
	}
	return pins
}

// quoteWord is a word as a shell takes it.
func quoteWord(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

// ssdApp is an app with a stand-in InferSSD packed beside its program.
func ssdApp(t *testing.T) (*App, *InferSSD) {
	t.Helper()
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "app"), 0o755); err != nil {
		t.Fatal(err)
	}
	a := NewApp(filepath.Join(dir, "it's Zoë's data"), 0, 0, "http://127.0.0.1:1")
	a.sys.RAMGB = 24
	p := a.ssd.(*InferSSD)
	p.exe, p.system = filepath.Join(dir, "app", "chimera"), "darwin-arm64"
	p.pins = fakePack(t, filepath.Dir(p.exe), "100101.1", "the first")
	backups, beside := outOfBackups, freeBesideEngineNow
	outOfBackups = func(string) {}
	freeBesideEngineNow = func() (int64, bool) { return 64 << 30, true } // room for another, whatever this computer is doing
	t.Cleanup(func() {
		a.engines.StopAll()
		outOfBackups, freeBesideEngineNow = backups, beside
		if left := leftOver(p); len(left) > 0 {
			t.Errorf("left running: %q", left)
		}
	})
	return a, p
}

func sayTo(lines *[]string) func(string) {
	return func(s string) { *lines = append(*lines, s) }
}

func textLines(t *testing.T, file string) []string {
	t.Helper()
	b, err := os.ReadFile(file)
	if err != nil {
		return nil
	}
	return strings.Split(strings.TrimSpace(string(b)), "\n")
}

// soon waits for something that takes a moment, longer on a busy computer.
func soon(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(30 * time.Second); !ok(); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("waited 30 s for %s", what)
		}
	}
}

// ---------- the list, and putting it in its place ----------

func TestTheListOfInferSSDReads(t *testing.T) {
	pins, err := readSSDPins(ssdRuntimeList)
	if err != nil {
		t.Fatal(err)
	}
	if pins.MacOS != 15 || pins.Files < 100 || pins.Bytes < 10e6 || pins.packName() != "inferssd-"+pins.Version+"-darwin-arm64.tar.xz" {
		t.Errorf("%+v", pins)
	}
	for _, system := range []string{"darwin-arm64", "windows-amd64-cuda", "windows-amd64-vulkan"} {
		if rel := pins.Releases[system]; !strings.Contains(rel.Path, pins.Version) || rel.Size < 1e7 {
			t.Errorf("%s: %+v", system, rel)
		}
	}
	for _, bad := range []string{
		"version ../1", "version 1.2.3", "release linux ../x.zip 10 " + strings.Repeat("a", 64), "release linux a/x.zip 10 " + strings.Repeat("a", 64),
		"release linux x.zip -4 " + strings.Repeat("a", 64), "release linux x.zip 10 abc", "macos soon", "files 0 10 " + strings.Repeat("a", 64), "something else",
	} {
		if _, err := readSSDPins(ssdRuntimeList + "\n" + bad + "\n"); err == nil {
			t.Errorf("%q was let through", bad)
		}
	}
	if _, err := readSSDPins("version 100101.1\n"); err == nil {
		t.Error("a list without its files line was let through")
	}
}

func TestInferSSDIsUnpackedOnceAndHeldToItsList(t *testing.T) {
	a, p := ssdApp(t)
	ctx := context.Background()
	if why := p.WhyNot(); why != "" {
		t.Fatal(why)
	}
	// What a crash left: half a program without its .ok, and a folder it was unpacked in.
	for _, f := range []string{filepath.Join(p.dir(), "bin", ssdStarter), filepath.Join(p.root, ownTempPrefix+"123", "in", "x")} {
		if err := os.MkdirAll(filepath.Dir(f), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(f, []byte("half"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	kept, held := make(chan string, 9), make(chan struct{})
	outOfBackups = func(dir string) { kept <- dir; <-held } // macOS takes its time over this just after a restart
	defer close(held)
	free := freeBytesAt
	defer func() { freeBytesAt = free }()
	var meanwhile []workItem
	freeBytesAt = func(string) int64 { meanwhile = a.underWayNow(); return 1e12 }
	var lines []string
	if err := p.Ready(ctx, sayTo(&lines)); err != nil {
		t.Fatal(err)
	}
	if len(meanwhile) != 1 || len(a.underWayNow()) != 0 { // an update of Chimera waits for that
		t.Errorf("what's under way as it's unpacked: %v, and after: %v", meanwhile, a.underWayNow())
	}
	if dir := <-kept; dir != p.root {
		t.Errorf("kept out of the backups: %s", dir)
	}
	if len(lines) != 1 || !strings.Contains(lines[0], "unpacking the program that runs it, once") {
		t.Errorf("%q", lines)
	}
	if entries, _ := os.ReadDir(p.root); len(entries) != 1 || entries[0].Name() != "100101.1" {
		t.Errorf("in its folder: %v", entries)
	}
	if st, err := os.Stat(p.program()); err != nil || st.Mode().Perm() != 0o755 {
		t.Errorf("its starter: %v %v", st, err)
	}
	ok := filepath.Join(p.dir(), ".ok")
	made, _ := os.Stat(ok)

	// It's there: nothing is unpacked again, by this Chimera or the next, though the packed file is gone.
	pack := p.pack()
	if err := os.Rename(pack, pack+".away"); err != nil {
		t.Fatal(err)
	}
	lines = nil
	next := NewInferSSD(a, a.dataDir)
	next.exe, next.system, next.pins = p.exe, p.system, p.pins
	for _, x := range []*InferSSD{p, next} {
		if err := x.Ready(ctx, sayTo(&lines)); err != nil || len(lines) > 0 {
			t.Fatalf("again: %v %q", err, lines)
		}
	}
	if why := next.WhyNot(); why != "" {
		t.Errorf("unpacked, it needs no packed file: %s", why)
	}

	// A file changed on the drive keeps its size, so it's seen when the files are read through: at the first
	// start of each Chimera.
	file := filepath.Join(p.dir(), "python", "lib", "some thing.py")
	if err := os.WriteFile(file, []byte("x = 2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	next = NewInferSSD(a, a.dataDir)
	next.exe, next.system, next.pins = p.exe, p.system, p.pins
	err := next.Ready(ctx, nil)
	if err == nil || !strings.Contains(err.Error(), "isn't in Chimera's app any more") {
		t.Fatalf("with nothing to unpack it from: %v", err)
	}
	if err := os.Rename(pack+".away", pack); err != nil {
		t.Fatal(err)
	}
	if err := next.Ready(ctx, nil); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(file); string(b) != "x = 1\n" {
		t.Errorf("a changed file stayed: %q", b)
	}
	if again, _ := os.Stat(ok); again.ModTime().Equal(made.ModTime()) {
		t.Error("it wasn't unpacked again")
	}
	// And one more file, or one that's gone.
	for _, change := range []func(){
		func() { _ = os.WriteFile(filepath.Join(p.dir(), "bin", "more"), []byte("x"), 0o755) },
		func() { _ = os.Remove(file) },
	} {
		change()
		next = NewInferSSD(a, a.dataDir)
		next.exe, next.system, next.pins = p.exe, p.system, p.pins
		if err := next.Ready(ctx, nil); err != nil {
			t.Fatal(err)
		}
		if fileExists(filepath.Join(p.dir(), "bin", "more")) || !fileExists(file) {
			t.Error("its folder isn't as it should be")
		}
	}

	// One that's cut short later on is seen by its size.
	if err := os.Truncate(file, 2); err != nil {
		t.Fatal(err)
	}
	if err := next.Ready(ctx, nil); err != nil || !sizeIs(file, 6) {
		t.Errorf("a file cut short: %v, put right: %v", err, sizeIs(file, 6))
	}
	// Under a model that runs from it nothing is put right, and the person hears what to do.
	addSSD(a, ssdModel{ID: "m", Name: "M", First: writeFakeModel(t, filepath.Join(t.TempDir(), "m.gguf"), fakeModel{}), Port: freePort(t), Context: 32768})
	if err := a.engines.Start(ctx, "m", nil); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	if err := p.Ready(ctx, nil); err == nil || !strings.Contains(err.Error(), "Stop the big model that's running, and try again") || fileExists(file) {
		t.Errorf("while one runs: %v", err)
	}
	a.engines.Stop("m")
	// Asked for several times at once, it's still unpacked once.
	var all sync.WaitGroup
	var count atomic.Int32
	for range 6 {
		all.Add(1)
		go func() {
			defer all.Done()
			if err := p.Ready(ctx, func(string) { count.Add(1) }); err != nil {
				t.Error(err)
			}
		}()
	}
	all.Wait()
	if count.Load() != 1 || !fileExists(file) {
		t.Errorf("unpacked %d times, there: %v", count.Load(), fileExists(file))
	}
}

func TestAPackThatIsntTheRightOneIsntUsed(t *testing.T) {
	_, p := ssdApp(t)
	right := p.pins
	p.pins.List = strings.Repeat("a", 64)
	if err := p.Ready(context.Background(), nil); err == nil || !strings.Contains(err.Error(), "what came with Chimera isn't whole") {
		t.Errorf("another list of files: %v", err)
	}
	p.pins = right
	b, err := os.ReadFile(p.pack())
	if err != nil {
		t.Fatal(err)
	}
	// One byte of a file is another, and then its list says so too.
	in, name := t.TempDir(), "python/lib/some thing.py"
	if out, err := exec.Command("/usr/bin/tar", "-xJf", p.pack(), "-C", in).CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	pack := func() {
		if out, err := exec.Command("/usr/bin/tar", "-cJf", p.pack(), "-C", in, ssdListName, "bin", "python", "licenses").CombinedOutput(); err != nil {
			t.Fatalf("%v %s", err, out)
		}
	}
	put := func(name, text string) {
		if err := os.WriteFile(filepath.Join(in, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	put(name, "x = 3\n")
	pack()
	if err := p.Ready(context.Background(), nil); err == nil || !strings.HasSuffix(err.Error(), "what came with Chimera isn't whole: "+name+" isn't what it should be") {
		t.Errorf("another byte: %v", err)
	}
	list, _ := os.ReadFile(filepath.Join(in, ssdListName))
	put(ssdListName, strings.Replace(string(list), sumOf([]byte("x = 1\n")), sumOf([]byte("x = 3\n")), 1))
	pack()
	if err := p.Ready(context.Background(), nil); err == nil || !strings.HasSuffix(err.Error(), "what came with Chimera isn't whole: its list of files isn't the one it should have") {
		t.Errorf("and another list: %v", err)
	}
	if err := os.WriteFile(p.pack(), b[:len(b)/2], 0o644); err != nil {
		t.Fatal(err)
	}
	if err := p.Ready(context.Background(), nil); err == nil || !strings.Contains(err.Error(), "couldn't be made ready") {
		t.Errorf("a pack that's cut short: %v", err)
	}
	if entries, _ := os.ReadDir(p.root); len(entries) != 0 {
		t.Errorf("left behind: %v", entries)
	}
	free := freeBytesAt
	freeBytesAt = func(string) int64 { return 10 }
	defer func() { freeBytesAt = free }()
	if err := p.Ready(context.Background(), nil); err == nil || !strings.Contains(err.Error(), "of free space") {
		t.Errorf("no room: %v", err)
	}
}

func TestANewerInferSSDTakesTheOldOnesPlaceOnceItRuns(t *testing.T) {
	a, p := ssdApp(t)
	first := writeFakeModel(t, filepath.Join(t.TempDir(), "m.gguf"), fakeModel{})
	addSSD(a, ssdModel{ID: "m", Name: "M", First: first, Port: freePort(t), Context: 8192})
	old := p.dir()
	if err := p.Ready(context.Background(), nil); err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(p.root, "home", "Library", "x") // what isn't a version stays
	if err := os.MkdirAll(other, 0o755); err != nil {
		t.Fatal(err)
	}
	p.pins = fakePack(t, filepath.Dir(p.exe), "100102.2", "the second")
	if err := p.Ready(context.Background(), nil); err != nil {
		t.Fatal(err)
	}
	if !fileExists(filepath.Join(old, ".ok")) {
		t.Error("the old one went before the new one had run")
	}
	a.engines.mu.Lock() // as its store makes the list again
	a.engines.specs = nil
	a.engines.mu.Unlock()
	addSSD(a, ssdModel{ID: "m", Name: "M", First: first, Port: freePort(t), Context: 8192})
	if err := a.engines.Start(context.Background(), "m", nil); err != nil {
		t.Fatal(err)
	}
	for begun := time.Now(); fileExists(old) && time.Since(begun) < 5*time.Second; {
		time.Sleep(20 * time.Millisecond)
	}
	if fileExists(old) || !fileExists(other) || !fileExists(p.program()) {
		t.Errorf("the old one there: %v, the rest: %v, the new one: %v", fileExists(old), fileExists(other), fileExists(p.program()))
	}
}

func TestWhyAComputerCantRunBigModels(t *testing.T) {
	_, p := ssdApp(t)
	major, home := macOSMajor, t.TempDir()
	macOSAtLeast(1) // it has been asked for now, so that the tests' own counts
	defer func() { macOSMajor = major }()
	t.Setenv("HOME", home)
	t.Setenv("PATH", "/usr/bin:/bin")
	for _, c := range []struct {
		system string
		macOS  int
		why    string
	}{
		{"darwin-arm64", 26, ""}, {"darwin-arm64", 15, ""}, {"darwin-arm64", 14, "Needs macOS 15 or newer"}, {"darwin-amd64", 15, "Needs a Mac with Apple silicon"},
		{"windows-amd64", 0, ""}, {"windows-arm64", 0, "Needs a Mac with Apple silicon, or a PC"},
		{"linux-amd64", 0, "On Linux, install InferSSD first (github.com/wici-ai/inferssd)"},
	} {
		p.system, macOSMajor = c.system, c.macOS
		if why := p.WhyNot(); why != c.why {
			t.Errorf("%s %d: %q", c.system, c.macOS, why)
		}
		if c.why == "" {
			continue
		}
		if err := p.Ready(context.Background(), nil); err == nil || err.Error() != "This computer can't run big models: "+lowerFirst(c.why) {
			t.Errorf("%s: %v", c.system, err)
		}
	}
	p.system, macOSMajor = "darwin-arm64", 15
	if err := p.Ready(context.Background(), nil); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(p.pack()); err != nil {
		t.Fatal(err)
	}
	if why := p.WhyNot(); why != "" {
		t.Errorf("unpacked earlier, it doesn't need the packed file: %q", why)
	}
	if err := os.WriteFile(filepath.Join(p.dir(), ".ok"), []byte("another\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if why := p.WhyNot(); why != "This Chimera came without InferSSD, the program that runs them" {
		t.Errorf("with neither: %q", why)
	}
	if err := p.Ready(context.Background(), nil); err == nil || err.Error() != "This Chimera came without the program that runs big models (InferSSD)" {
		t.Errorf("%v", err)
	}
}

// ---------- the engine ----------

func TestABigModelGetsHalfTheMemoryAndAPlaceOfItsOwn(t *testing.T) {
	a, p := ssdApp(t)
	for gb, mib := range map[float64]string{16: "8192", 24: "12288", 36: "18432", 48: "24576", 64: "32768", 96: "49152"} {
		a.sys.RAMGB = gb
		spec := p.Spec(ssdModel{ID: "m-1", Name: "M", First: "/models/m-00001-of-00002.gguf", Vision: "/models/eye.gguf", Port: 8120, Context: 65536, MaxContext: 262144, MaxTokens: 32768,
			Thinking: []string{"off", "low"}, DefaultThinking: "low"})
		if i := slices.Index(spec.Command, "--set"); i < 0 || spec.Command[i+1] != "host.budget_mib="+mib {
			t.Errorf("%.0f GB: %q", gb, spec.Command)
		}
		if spec.Context != 65536 || spec.MaxContext != 262144 || spec.MaxTokens != 32768 || spec.Vision != "/models/eye.gguf" || !spec.toolsOn() || !spec.FreeOllama ||
			spec.StartSeconds != 1800 || spec.idle() != 20*time.Minute || !isInferSSD(spec) || spec.SSD == nil {
			t.Errorf("%+v", spec)
		}
		argv := spec.argv(spec.ModelPaths[0])
		if want := []string{p.program(), "serve", "-m", "/models/m-00001-of-00002.gguf", "--port", "8120", "--context", "65536"}; !slices.Equal(argv[:len(want)], want) {
			t.Errorf("%q", argv)
		}
		if !slices.Contains(spec.Env, "HOME="+filepath.Join(a.dataDir, "inferssd", "home")) || !slices.Contains(spec.Env, "INFERSSD_HOME="+filepath.Join(a.dataDir, "inferssd", "run", "m-1")) {
			t.Errorf("%q", spec.Env)
		}
	}
	a.sys.RAMGB = 0 // not looked at yet: it's read, and never left out, which would give it all
	p.ramGB = 0
	if spec := p.Spec(ssdModel{ID: "m"}); slices.Contains(spec.Command, "host.budget_mib=0") {
		t.Errorf("%q", spec.Command)
	}
	// With one window, its chats don't grow, and the Context slider doesn't go past it.
	first := writeFakeModel(t, filepath.Join(t.TempDir(), "m.gguf"), fakeModel{})
	addSSD(a, ssdModel{ID: "one", Name: "One", First: first, Port: 8121, Context: 16384})
	if _, err := a.engines.SetContext("one", 32768); err == nil || !strings.HasPrefix(err.Error(), "One holds at most 16K tokens on this computer") {
		t.Errorf("%v", err)
	}
	if spec, _ := a.engines.Spec("one"); spec.Grows || slices.Contains(spec.Command, "--prompt-pass") {
		t.Errorf("%+v", spec)
	}
}

// What an engine of the person's own is sent stays as it was, byte for byte. A big model of Chimera's has its
// level where only its own template reads it: InferSSD weighs one of its own over it otherwise.
func TestThinkingGoesWhereEachServerReadsIt(t *testing.T) {
	_, p := ssdApp(t)
	hy := p.Spec(ssdModel{ID: "hy", Name: "Hy", First: "/x/hy.gguf", Port: 1, Thinking: []string{"off", "high"}, DefaultThinking: "high", ThinkingOff: "no_think"})
	body := map[string]any{}
	hy.thinkingFields("off", body)
	if b, _ := json.Marshal(body); string(b) != `{"chat_template_kwargs":{"enable_thinking":false,"reasoning_effort":"no_think"}}` {
		t.Errorf("a model with a word of its own for no thinking gets %s", b)
	}
	own := EngineSpec{ID: "x", Command: []string{"/x/inferssd-qwen"}, Thinking: []string{"off", "on", "low", "xhigh"}, DefaultThinking: "low"}
	big := own
	big.SSD = &ssdEngine{}
	for level, want := range map[string][2]string{
		"off":   {`{"chat_template_kwargs":{"enable_thinking":false}}`, `{"chat_template_kwargs":{"enable_thinking":false}}`},
		"on":    {`{"chat_template_kwargs":{"enable_thinking":true}}`, `{"chat_template_kwargs":{"enable_thinking":true}}`},
		"low":   {`{"chat_template_kwargs":{"enable_thinking":true},"reasoning_effort":"low"}`, `{"chat_template_kwargs":{"enable_thinking":true,"reasoning_effort":"low"}}`},
		"xhigh": {`{"chat_template_kwargs":{"enable_thinking":true},"reasoning_effort":"xhigh"}`, `{"chat_template_kwargs":{"enable_thinking":true,"reasoning_effort":"xhigh"}}`},
		"":      {`{"chat_template_kwargs":{"enable_thinking":true},"reasoning_effort":"low"}`, `{"chat_template_kwargs":{"enable_thinking":true,"reasoning_effort":"low"}}`},
		"max":   {`{}`, `{}`}, // it doesn't know that one
	} {
		for i, spec := range []EngineSpec{own, big} {
			body := map[string]any{}
			spec.thinkingFields(level, body)
			if b, _ := json.Marshal(body); string(b) != want[i] {
				t.Errorf("%q, a big model %v: %s, not %s", level, i == 1, b, want[i])
			}
		}
	}
}

func TestABigModelStartsAnswersAndStops(t *testing.T) {
	a, p := ssdApp(t)
	port := freePort(t)
	first := writeFakeModel(t, filepath.Join(t.TempDir(), "Alex's model.gguf"), fakeModel{Measure: 2500, Draft: 2500})
	addSSD(a, ssdModel{ID: "m", Name: "Big One", First: first, Port: port, Context: 65536, MaxTokens: 4096, Thinking: []string{"off", "low"}, DefaultThinking: "low"})
	s := newTalk()
	final := talk(context.Background(), a, "m", "hello", "low", s)
	if final.Type != "done" || s.words.String() != "think hard. Hello there." {
		t.Fatalf("%+v %q", final, s.words.String())
	}
	var stages []string
	for _, l := range s.lines() {
		if i := strings.LastIndex(l, " ("); i > 0 && strings.HasSuffix(l, " s)") {
			l = l[:i]
		}
		if len(stages) == 0 || stages[len(stages)-1] != l {
			stages = append(stages, l)
		}
	}
	want := []string{
		"Getting it ready: unpacking the program that runs it, once…",
		"Making room: unloading Ollama's idle models…",
		"Getting it ready: measuring this computer, once (a few minutes)…",
		"Getting it ready: trying how fast it writes here, once (a minute or two)…",
	}
	at := 0
	for _, l := range stages {
		if at < len(want) && l == want[at] {
			at++
		}
	}
	if at < len(want) {
		t.Errorf("%q isn't among them, in order: %q", want[at], stages)
	}
	if req := lastRequest(t, first+".requests"); req["reasoning_effort"] != nil || req["chat_template_kwargs"].(map[string]any)["reasoning_effort"] != "low" {
		t.Errorf("sent: %v", req)
	}
	// Where it was told to keep what it writes, and what it was started with.
	ran := textLines(t, filepath.Join(p.root, "serves.txt"))
	if len(ran) != 1 || !strings.Contains(ran[0], " --prompt-pass 32768 --prompt-cache-mib 4096 | HOME="+p.home()+" INFERSSD_HOME="+p.runHome("m")) || !strings.Contains(ran[0], "--port "+strconv.Itoa(port)+" ") {
		t.Errorf("%q", ran)
	}
	// Stop ends its reply too, and the next start measures nothing.
	s = newTalk()
	done := make(chan genEvent, 1)
	go func() { done <- talk(context.Background(), a, "m", "slow", "off", s) }()
	<-s.first
	a.engines.Stop("m")
	if final := <-done; final.Type != "cancelled" {
		t.Errorf("its reply: %+v", final)
	}
	if left := leftOver(p); len(left) > 0 {
		t.Errorf("left: %q", left)
	}
	s = newTalk()
	if final := talk(context.Background(), a, "m", "hello", "off", s); final.Type != "done" {
		t.Fatalf("%+v", final)
	}
	if l := strings.Join(s.lines(), "\n"); strings.Contains(l, "measuring this computer") || strings.Contains(l, "unpacking") {
		t.Errorf("its second start: %s", l)
	}
}

// With a projector it's shown a chat's pictures, as the person's own engines are. One that its server can't load is
// left out, and it answers without.
func TestABigModelSeesPictures(t *testing.T) {
	a, _ := ssdApp(t)
	home := t.TempDir()
	if err := os.Mkdir(filepath.Join(home, "Documents"), 0o755); err != nil { // a chat with files gets a folder there
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	up := uploader(t, a)
	for name, says := range map[string]string{"mmproj-eye.gguf": "Hello there. I see 1 picture.", "mmproj-wrong.gguf": "Hello there."} {
		id, proj := strings.TrimSuffix(name, ".gguf"), fakeProjector(t, name, true)
		first := writeFakeModel(t, filepath.Join(t.TempDir(), "m.gguf"), fakeModel{})
		addSSD(a, ssdModel{ID: id, Name: "M", First: first, Vision: proj, Port: freePort(t), Context: 65536, MaxTokens: 4096})
		if sees, why := a.engines.Sees(id); !sees {
			t.Fatalf("%s: %s", name, why)
		}
		gen, err := a.gens.Start(chatReq{Message: "what is this?", Model: "engine:" + id, Attachments: []chatAttachment{up("red.png", pngOf(t, flat(100, 50, color.NRGBA{220, 20, 20, 255})))}})
		if err != nil {
			t.Fatal(err)
		}
		said := statusesOf(gen)
		waitSaved(t, a, gen)
		sess, _ := a.sessions.Get(gen.sessionID)
		reply, req := sess.Messages[1], lastRequest(t, first+".requests")
		if reply.Content != says || reply.Status != "" {
			t.Errorf("%s: %+v", name, reply)
		}
		if name == "mmproj-eye.gguf" {
			if req["_mmproj"] != proj || req["_image_max"] != "1024" || reply.Note != "" {
				t.Errorf("%s: projector %v, %v; note %q", name, req["_mmproj"], req["_image_max"], reply.Note)
			}
			continue
		}
		if req["_mmproj"] != nil || !strings.Contains(said(), "Starting M again without its vision projector, which its server couldn't load…") ||
			!strings.HasPrefix(reply.Note, "M couldn't see this chat's pictures in this reply: its server couldn't load its vision projector (") || strings.Contains(reply.Note, "engines.json") {
			t.Errorf("%s: projector %v, note %q; %s", name, req["_mmproj"], reply.Note, said())
		}
	}
}

// A port something else has isn't taken for the model's own server, as an engine's in engines.json is, and
// two models never share one.
func TestABigModelTakesAPortNothingElseHas(t *testing.T) {
	a, p := ssdApp(t)
	free, beside := freeMemoryNow, freeBesideEngineNow // room for both, whatever this computer is doing
	freeMemoryNow = func() (int64, bool) { return 64 << 30, true }
	freeBesideEngineNow = freeMemoryNow
	defer func() { freeMemoryNow, freeBesideEngineNow = free, beside }()
	other, _ := engineApp(t, nil) // a healthy server of another kind
	if err := other.engines.Start(context.Background(), "fake", nil); err != nil {
		t.Fatal(err)
	}
	port := other.engines.specs[0].Port
	dir := t.TempDir()
	for _, id := range []string{"one", "two"} {
		addSSD(a, ssdModel{ID: id, Name: id, First: writeFakeModel(t, filepath.Join(dir, id+".gguf"), fakeModel{}), Port: port, Context: 32768})
	}
	for _, id := range []string{"one", "two"} {
		if final := talk(context.Background(), a, id, "echo "+id, "", newTalk()); final.Type != "done" {
			t.Fatalf("%s: %+v", id, final)
		}
	}
	// Two that start at the same moment: neither listens yet as the other looks for its port.
	was := p.ports
	p.ports = map[string]int{}
	three := p.takePort("three", 0)
	if four := p.takePort("four", three); three == 0 || four == 0 || three == four {
		t.Errorf("at the same moment: %d and %d", three, four)
	}
	p.ports = was
	one, two := (&ssdEngine{p: p, id: "one"}).port(0), (&ssdEngine{p: p, id: "two"}).port(0)
	if one == port || two == port || one == two {
		t.Errorf("ports %d and %d, with %d taken", one, two, port)
	}
	for _, id := range []string{"one", "two"} {
		if b, _ := os.ReadFile(filepath.Join(dir, id+".gguf.requests")); !strings.Contains(string(b), "echo "+id) || strings.Count(string(b), "\n") != 1 {
			t.Errorf("%s was asked: %s", id, b)
		}
	}
	for _, v := range a.engines.Views() {
		if v.External || v.Status != "ready" {
			t.Errorf("%+v", v)
		}
	}
}

func TestStoppingABigModelWhileItMeasures(t *testing.T) {
	a, p := ssdApp(t)
	first := writeFakeModel(t, filepath.Join(t.TempDir(), "m.gguf"), fakeModel{Measure: 60000})
	addSSD(a, ssdModel{ID: "m", Name: "M", First: first, Port: freePort(t), Context: 32768})
	s := newTalk()
	ctx, stop := context.WithCancel(context.Background())
	done := make(chan genEvent, 1)
	go func() { done <- talk(ctx, a, "m", "hello", "", s) }()
	soon(t, "its measuring to begin", func() bool { return strings.Contains(strings.Join(s.lines(), "\n"), "measuring this computer, once") })
	began := time.Now()
	stop()
	if final := <-done; final.Type != "cancelled" || time.Since(began) > 5*time.Second {
		t.Errorf("%+v after %s", final, time.Since(began))
	}
	if left := leftOver(p); len(left) > 0 {
		t.Errorf("left: %q", left)
	}
	if v := a.engines.Views()[0]; v.Status != "stopped" {
		t.Errorf("%+v", v)
	}
}

func TestInferSSDsWordsForAPerson(t *testing.T) {
	a, p := ssdApp(t)
	dir := t.TempDir()
	fails := func(path string) string {
		return "inferssd: owned native execution failed: server exited before a requested stop; see /x/runs/y\nLast lines of server.log:\nllama_model_load: error loading model: " + path + "\nmain: exiting due to model loading error"
	}
	i := 0
	for want, m := range map[string]fakeModel{
		"M didn't start: its model's file isn't complete. Download it again":                                                                            {Says: fails("tensor 'blk.1' data is not within the file bounds, model is corrupted or incomplete")},
		"M didn't start: InferSSD doesn't know this kind of model yet (nosuch-one)":                                                                     {Says: fails("unknown model architecture: 'nosuch-one'")},
		"M didn't start: a part of its model is missing or can't be read: m-00002-of-00002.gguf. Put it beside the others, or download the model again": {Says: fails("failed to load GGUF split from /a folder/m-00002-of-00002.gguf")},
		"M didn't start: InferSSD can't read its model's file. Download it again":                                                                       {Says: "inferssd: error: /x/m.gguf: llama_model_loader: failed to load model from /x/m.gguf"},
		"M didn't start: another program took its port as it started. Try again":                                                                        {Says: "inferssd: owned listener port is already in use"},
		"M didn't start: the drive Chimera keeps its data on is full. Make some room (1 GB or more) and try again":                                      {Says: "OSError: [Errno 28] No space left on device"},
		"M didn't start: there wasn't enough memory for it. Close other apps, or give it a smaller window, and try again":                               {Says: "inferssd: owned native execution failed: server exited before a requested stop; see /x\nLast lines of server.log:\n4 libsystem 0x000000018a98cba8 thread_start + 8", Server: "error: Insufficient Memory (00000008:kIOGPUCommandBufferCallbackErrorOutOfMemory)"},
		"M didn't start: something nobody has seen yet":                                                                                                 {Says: "something nobody has seen yet"},
	} {
		i++
		id := "m" + strconv.Itoa(i)
		addSSD(a, ssdModel{ID: id, Name: "M", First: writeFakeModel(t, filepath.Join(dir, id+".gguf"), m), Port: freePort(t), Context: 32768})
		if err := a.engines.Start(context.Background(), id, nil); err == nil || err.Error() != want {
			t.Errorf("%v\nnot %s", err, want)
		}
	}
	// What its server refuses is told as it said it, with nothing about engines.json, which isn't how it got here.
	addSSD(a, ssdModel{ID: "refuses", Name: "M", First: writeFakeModel(t, filepath.Join(dir, "refuses.gguf"), fakeModel{Refuses: "not like this"}), Port: freePort(t), Context: 65536})
	if final := a.engines.RunWith(context.Background(), "refuses", []ChatMessage{{Role: "user", Content: "hello"}}, engineRun{}, func(genEvent) {}); final.Type != "error" || final.Error != "M said 400: not like this" {
		t.Errorf("%+v", final)
	}
	// One that ends later says so on its card.
	addSSD(a, ssdModel{ID: "later", Name: "M", First: writeFakeModel(t, filepath.Join(dir, "later.gguf"), fakeModel{Later: "error: Insufficient Memory (x)"}), Port: freePort(t), Context: 32768})
	if err := a.engines.Start(context.Background(), "later", nil); err != nil {
		t.Fatal(err)
	}
	var state, why string
	soon(t, "the later end", func() bool { state, why = a.engines.StatusOf("later"); return state == "error" })
	if why != "M stopped by itself: there wasn't enough memory for it. Close other apps, or give it a smaller window, and try again" {
		t.Error(why)
	}
	if !p.whole {
		t.Error("a model that ended later says nothing of the program's own files")
	}
	addSSD(a, ssdModel{ID: "no", Name: "M", First: writeFakeModel(t, filepath.Join(dir, "no.gguf"), fakeModel{Says: "no"}), Port: freePort(t), Context: 32768})
	if err := a.engines.Start(context.Background(), "no", nil); err == nil || p.whole {
		t.Errorf("after a start that failed (%v), they're read through again", err)
	}
}

// What a start is busy with is in its log until its server has its settings: from then on it loads the model.
func TestWhatABigModelsStartIsBusyWith(t *testing.T) {
	log, s := filepath.Join(t.TempDir(), "m.log"), &ssdEngine{}
	text := ""
	for _, c := range [][2]string{
		{"Starting API at http://127.0.0.1:8120/v1", ""},
		{"inferssd launch: measuring this machine before its first launch", "Getting it ready: measuring this computer, once (a few minutes)…"},
		{"inferssd launch: CPU probe: ggml compute and DRAM read with 1,2,4 threads", "Getting it ready: measuring this computer, once (a few minutes)…"},
		{"inferssd launch: measuring the model's decode steps with its draft head; later launches reuse the measurement", "Getting it ready: trying how fast it writes here, once (a minute or two)…"},
		{`{"settings": "/x/settings.ssd", "telemetry": ""}`, ""},
		{"load: something else", ""},
	} {
		text += c[0] + "\n"
		if err := os.WriteFile(log, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		if got := s.doing(log); got != c[1] {
			t.Errorf("after %q: %q", c[0], got)
		}
	}
}

func TestABigModelNeedsRoomForWhatItWrites(t *testing.T) {
	a, p := ssdApp(t)
	first := writeFakeModel(t, filepath.Join(t.TempDir(), "m.gguf"), fakeModel{})
	addSSD(a, ssdModel{ID: "m", Name: "M", First: first, Port: freePort(t), Context: 32768})
	// One whose longest chat takes 8.6 GB: it's kept on the drive whole, also by a start with a shorter window.
	addSSD(a, ssdModel{ID: "long", Name: "Long", First: writeFakeModel(t, filepath.Join(t.TempDir(), "long.gguf"), fakeModel{}), Port: freePort(t), Context: 32768, MaxContext: 262144, ChatToken: 32768})
	if err := p.Ready(context.Background(), nil); err != nil {
		t.Fatal(err)
	}
	free := freeBytesAt
	defer func() { freeBytesAt = free }()
	for room, cache := range map[int64]string{100e9: "10240", 12e9: "3814"} {
		freeBytesAt = func(string) int64 { return room }
		if err := a.engines.Start(context.Background(), "long", nil); err != nil {
			t.Fatal(err)
		}
		if ran := textLines(t, filepath.Join(p.root, "serves.txt")); !strings.Contains(ran[len(ran)-1], "--context 32768 ") || !strings.Contains(ran[len(ran)-1], "--prompt-cache-mib "+cache+" ") {
			t.Errorf("a long chat's, with %d free: %s", room, ran[len(ran)-1])
		}
		a.engines.Stop("long")
	}
	for room, cache := range map[int64]string{400e6: "", 2e9: "256", 6e9: "953", 100e9: "4096"} {
		freeBytesAt = func(string) int64 { return room }
		err := a.engines.Start(context.Background(), "m", nil)
		if cache == "" {
			if err == nil || err.Error() != "M can't start: the drive Chimera keeps its data on is nearly full (400 MB left). It needs 1 GB there while it runs: make some room and try again" {
				t.Errorf("%v", err)
			}
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		ran := textLines(t, filepath.Join(p.root, "serves.txt"))
		if !strings.Contains(ran[len(ran)-1], "--prompt-cache-mib "+cache+" ") {
			t.Errorf("with %d free: %s", room, ran[len(ran)-1])
		}
		a.engines.Stop("m")
	}
}

func TestOnlyTheLastStartsKeepTheirLogs(t *testing.T) {
	a, p := ssdApp(t)
	first := writeFakeModel(t, filepath.Join(t.TempDir(), "m.gguf"), fakeModel{})
	addSSD(a, ssdModel{ID: "m", Name: "M", First: first, Port: freePort(t), Context: 32768})
	state := filepath.Join(p.runHome("m"), "state")
	keep := []string{filepath.Join(state, "runs", "notes"), filepath.Join(state, "other.json")}
	for _, f := range keep {
		if err := os.MkdirAll(f, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for i := range 30 {
		name, at := fmt.Sprintf("%032x", i), time.Now().Add(-time.Duration(100-i)*time.Hour)
		run, policy := filepath.Join(state, "runs", name), filepath.Join(state, "policy-"+name+".json")
		if err := os.Mkdir(run, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(policy, []byte("{}"), 0o644); err != nil {
			t.Fatal(err)
		}
		for _, f := range []string{run, policy} {
			if err := os.Chtimes(f, at, at); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := a.engines.Start(context.Background(), "m", nil); err != nil {
		t.Fatal(err)
	}
	runs, _ := os.ReadDir(filepath.Join(state, "runs"))
	policies, _ := filepath.Glob(filepath.Join(state, "policy-*.json"))
	if len(runs) != ssdRuns+2 || len(policies) != ssdRuns+1 { // this start's own, and the notes
		t.Errorf("%d folders and %d files", len(runs), len(policies))
	}
	if fileExists(filepath.Join(state, "runs", fmt.Sprintf("%032x", 9))) || !fileExists(filepath.Join(state, "runs", fmt.Sprintf("%032x", 10))) {
		t.Error("the newest aren't the ones that stayed")
	}
	for _, f := range keep {
		if !fileExists(f) {
			t.Errorf("%s went", f)
		}
	}
}

// An update from another computer doesn't bring what both builds have the same: the packed program is taken from
// the Chimera that runs there (update_run.go).
func TestAnUpdateDoesntSendInferSSDAgain(t *testing.T) {
	r := newUpdateRig(t)
	updateHere = "darwin/arm64" // newUpdateRig puts it back
	pins, err := readSSDPins(ssdRuntimeList)
	if err != nil {
		t.Fatal(err)
	}
	pack := "Contents/Resources/" + pins.packName()
	files := map[string]string{"Contents/Info.plist": "<plist/>", pack: strings.Repeat("packed ", 400_000), "Contents/Resources/inferssd-licenses/LICENSE": "do as you like"}
	app := filepath.Join(t.TempDir(), "Chimera.app")
	put := func(name, text string) {
		file := filepath.Join(app, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		writeScript(t, file, text)
	}
	for name, text := range files {
		put(name, text)
	}
	put("Contents/MacOS/chimera", scriptChimera("1.3.0", stampA))
	files["Contents/MacOS/chimera"] = scriptChimera(Version, stampB)
	var all [][]byte
	for _, text := range files {
		all = append(all, []byte(text))
	}
	from := writeUpdate(t, r.key, testManifest(stampB, map[string]updatePlatform{updateHere: macApp(files)}), all...)
	if _, err := r.host.updates.store.add(from, r.host.updates.version, r.host.updates.stamp); err != nil {
		t.Fatal(err)
	}
	fx2 := r.app(t, stampA)
	fx2.updates.runs = func() ownPlace {
		return ownPlace{Place: app, Program: "Contents/MacOS/chimera", How: runsPlain}
	}
	defer fx2.underWay("a model is being downloaded")() // it goes no further than that (nor could it: nobody signed this one)
	r.join(t, fx2, "FX2")
	if n, err := r.host.updates.Send([]string{fx2.config().DeviceID}, false); n != 1 || err != nil {
		t.Fatalf("asked %d: %v", n, err)
	}
	r.beat(fx2)
	var got *updatePackage
	eventually(t, "FX2 to have it", func() bool { got = fx2.updates.store.madeAt(stampB); return got != nil && got.have[updateHere] })
	program, packed := sumOf([]byte(files["Contents/MacOS/chimera"])), sumOf([]byte(files[pack]))
	if n, own := r.seen.count("GET /v1/update/files/"), r.seen.count("GET /v1/update/files/"+program); n != 1 || own != 1 {
		t.Errorf("it asked for %d files, its new program %d times", n, own)
	}
	if fileSum(got.blob(packed)) != packed {
		t.Error("the packed program isn't in the update it has")
	}
}

// ---------- what's left of a run ----------

// leaveBehind starts a program that looks like one InferSSD left: its command line as given, holding a lock,
// deaf to a polite end.
func leaveBehind(t *testing.T, lock string, argv ...string) *exec.Cmd {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(lock), 0o755); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(os.Args[0])
	cmd.Args = append([]string{argv[0], "-test.run=^TestFakeLeftover$", "--", "fake-leftover", lock}, argv[1:]...)
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	if _, err := out.Read(make([]byte, 1)); err != nil {
		t.Fatal(err)
	}
	go func() { _ = cmd.Wait() }()
	t.Cleanup(func() { _ = cmd.Process.Kill() })
	return cmd
}

func TestFakeLeftover(t *testing.T) {
	args := flag.Args()
	if len(args) < 2 || args[0] != "fake-leftover" {
		t.Skip("only runs as something left behind for the other tests")
	}
	signal.Ignore(syscall.SIGTERM, os.Interrupt)
	f, err := os.OpenFile(args[1], os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil || syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) != nil {
		os.Exit(1)
	}
	fmt.Print("x")
	time.Sleep(2 * time.Minute)
	runtime.KeepAlive(f) // Go closes a file nobody uses any more, and the lock would go with it
	os.Exit(0)
}

func quickEnds(t *testing.T, all, guard time.Duration) {
	oldAll, oldGuard := ssdEndWait, ssdGuardWait
	ssdEndWait, ssdGuardWait = all, guard
	t.Cleanup(func() { ssdEndWait, ssdGuardWait = oldAll, oldGuard })
}

// On a drive that was full, a run's guardian stays and holds its lock for good. It's ended, and nothing else
// is, however like it.
func TestTheGuardianOfAFullDriveIsEnded(t *testing.T) {
	a, p := ssdApp(t)
	quickEnds(t, 40*time.Second, 300*time.Millisecond)
	t.Setenv("LC_ALL", "C") // as good as none, which is what an app opened from the Dock has: the folder's accent is still read
	first := writeFakeModel(t, filepath.Join(t.TempDir(), "m.gguf"), fakeModel{})
	addSSD(a, ssdModel{ID: "m", Name: "M", First: first, Port: freePort(t), Context: 32768})
	python := filepath.Join(p.dir(), "python", "bin", "python3")
	guard := func(program, root, id string) []string {
		return []string{program, "-I", "-m", "inferssd.platform.worker", "--guardian", "--spec", filepath.Join(root, "run", id, "state", "runs", "0a1b", "runtime.json"), "--controller-fd", "5"}
	}
	lockOf := func(id string) string { return filepath.Join(p.runHome(id), "state", "runtime.lock") }
	spare := filepath.Join(t.TempDir(), "x.lock")
	mine := leaveBehind(t, lockOf("m"), guard(python, p.root, "m")...)
	others := []*exec.Cmd{
		leaveBehind(t, lockOf("other"), guard(python, p.root, "other")...),                                   // another model's
		leaveBehind(t, spare+"1", guard("/Users/alex/inferssd/python/bin/python3", p.root, "m")...),          // another program
		leaveBehind(t, spare+"2", guard(python+"-not", "/Users/alex/inferssd", "m")...),                      // another InferSSD's run
		leaveBehind(t, spare+"3", "/bin/look", guard(python, p.root, "m")[0], guard(python, p.root, "m")[6]), // one that only names them
	}
	s, began := newTalk(), time.Now()
	if final := talk(context.Background(), a, "m", "hello", "", s); final.Type != "done" {
		t.Fatalf("%+v %q", final, s.lines())
	}
	if took := time.Since(began); pidAlive(mine.Process.Pid) || took > 20*time.Second {
		t.Errorf("after %s, the guardian is still there: %v", took, pidAlive(mine.Process.Pid))
	}
	for i, o := range others {
		if !pidAlive(o.Process.Pid) {
			t.Errorf("number %d was ended too", i+1)
		}
		_ = o.Process.Kill()
	}
}

// A server whose Chimera was killed goes on for a while: a start waits for it, and says so. One that never
// ends is ended after all that time.
func TestAStartWaitsForWhatIsLeftOfTheLastRun(t *testing.T) {
	a, p := ssdApp(t)
	quickEnds(t, 4*time.Second, 300*time.Millisecond)
	first := writeFakeModel(t, filepath.Join(t.TempDir(), "m.gguf"), fakeModel{})
	addSSD(a, ssdModel{ID: "m", Name: "M", First: first, Port: freePort(t), Context: 32768})
	server := []string{filepath.Join(p.dir(), "bin", ssdServerName), "-m", "x", "--ssd-settings", filepath.Join(p.runHome("m"), "state", "runs", "0a1b", "settings.ssd")}
	lock := filepath.Join(p.runHome("m"), "state", "runtime.lock")

	const waiting = "Waiting for what's left of its last run to end…"
	left := leaveBehind(t, lock, server...)
	s, gone := newTalk(), left.Process
	go func() { // it ends by itself once it's waited for
		for range 400 {
			if slices.Contains(s.lines(), waiting) {
				break
			}
			time.Sleep(50 * time.Millisecond)
		}
		_ = gone.Kill()
	}()
	if final := talk(context.Background(), a, "m", "hello", "", s); final.Type != "done" {
		t.Fatalf("%+v", final)
	}
	if !slices.Contains(s.lines(), waiting) {
		t.Errorf("%q", s.lines())
	}
	a.engines.Stop("m")

	left = leaveBehind(t, lock, server...)
	began := time.Now()
	if final := talk(context.Background(), a, "m", "hello", "", newTalk()); final.Type != "done" {
		t.Fatalf("%+v", final)
	}
	if took := time.Since(began); took < 4*time.Second || pidAlive(left.Process.Pid) {
		t.Errorf("after %s, still there: %v", took, pidAlive(left.Process.Pid))
	}
	a.engines.Stop("m")

	// Held by something that isn't Chimera's, it isn't touched, and the person is told.
	left = leaveBehind(t, lock, "/usr/local/bin/something")
	err := a.engines.Start(context.Background(), "m", nil)
	if err == nil || err.Error() != "M can't start: its last run hasn't ended yet. Try again in a moment" || !pidAlive(left.Process.Pid) {
		t.Errorf("%v, there: %v", err, pidAlive(left.Process.Pid))
	}
	_ = left.Process.Kill()
}

// What a Chimera that was killed left is seen to as the next one starts, though no model does; a model's own
// start is never taken for that.
func TestWhatAKilledChimeraLeftIsSeenToAtTheNextStart(t *testing.T) {
	a, p := ssdApp(t)
	quickEnds(t, 1500*time.Millisecond, 300*time.Millisecond)
	first := writeFakeModel(t, filepath.Join(t.TempDir(), "m.gguf"), fakeModel{})
	addSSD(a, ssdModel{ID: "m", Name: "M", First: first, Port: freePort(t), Context: 32768})
	lock := filepath.Join(p.runHome("m"), "state", "runtime.lock")
	guard := []string{filepath.Join(p.dir(), "python", "bin", "python3"), "-m", "inferssd.platform.worker", "--guardian", "--spec", filepath.Join(p.runHome("m"), "state", "runs", "0a1b", "runtime.json")}
	left := leaveBehind(t, lock, guard...)
	a.ssdStart()
	soon(t, "the guardian to end", func() bool { return !pidAlive(left.Process.Pid) })
	if lockedBy(lock) {
		t.Error("its lock is still held")
	}

	left = leaveBehind(t, lock, guard...)
	a.ssdStart()
	if final := talk(context.Background(), a, "m", "hello", "", newTalk()); final.Type != "done" {
		t.Fatalf("%+v", final)
	}
	time.Sleep(3 * time.Second) // well past the time after which what's left is ended
	if st, why := a.engines.StatusOf("m"); st != "ready" {
		t.Errorf("the model's own start was taken for something left: %s %s", st, why)
	}
}

// Left alone for a while its server stops, and quitting takes all of them along, one that's writing too: soon, and
// with nothing left behind, though a program of one stays when its server ends (the guardian of a full drive, or
// one that hangs).
func TestAnIdleBigModelStopsAndQuittingEndsThemAll(t *testing.T) {
	a, p := ssdApp(t)
	quickEnds(t, 30*time.Second, 300*time.Millisecond)
	dir := t.TempDir()
	for id, m := range map[string]fakeModel{"one": {}, "guarded": {Leaves: "--guardian --spec"}, "hangs": {Leaves: "-m x --ssd-settings"}} {
		addSSD(a, ssdModel{ID: id, Name: id, First: writeFakeModel(t, filepath.Join(dir, id+".gguf"), m), Port: freePort(t), Context: 32768})
	}
	says := func(id, text string, s *replyTalk) genEvent { return talk(context.Background(), a, id, text, "", s) }
	if final := says("one", "hello", newTalk()); final.Type != "done" {
		t.Fatalf("%+v", final)
	}
	a.engines.mu.Lock()
	a.engines.engines["one"].lastUsed = time.Now().Add(-21 * time.Minute)
	a.engines.mu.Unlock()
	go a.engines.idleLoop()
	soon(t, "the idle one to stop", func() bool { st, _ := a.engines.StatusOf("one"); return st == "stopped" })
	soon(t, "all of it to end", func() bool { return len(leftOver(p)) == 0 })

	for _, id := range []string{"guarded", "hangs"} {
		if final := says(id, "hello", newTalk()); final.Type != "done" {
			t.Fatalf("%s: %+v", id, final)
		}
	}
	if left := leftOver(p); len(left) != 2 {
		t.Fatalf("the programs that stay aren't there: %q", left)
	}
	s, done := newTalk(), make(chan genEvent, 1)
	go func() { done <- says("one", "slow", s) }()
	<-s.first
	a.Quit()
	began := time.Now()
	a.Shutdown()
	if took := time.Since(began); took > 5*time.Second {
		t.Errorf("quitting took %s", took)
	}
	if left := leftOver(p); len(left) > 0 {
		t.Errorf("left: %q", left)
	}
	if final := <-done; final.Type != "cancelled" {
		t.Errorf("the reply: %+v", final)
	}
}

func TestBigModelsRunSideBySideWhenTheMemoryAllowsIt(t *testing.T) {
	a, _ := ssdApp(t)
	dir := t.TempDir()
	for _, id := range []string{"one", "two"} {
		addSSD(a, ssdModel{ID: id, Name: id, First: writeFakeModel(t, filepath.Join(dir, id+".gguf"), fakeModel{Measure: 1000}), Port: freePort(t), Context: 32768})
	}
	own := func(id string) EngineSpec {
		return EngineSpec{ID: id, Name: id, Command: []string{"/x/inferssd-qwen"}, ModelPaths: []string{filepath.Join(dir, "one.gguf")}}
	}
	one, _ := a.engines.Spec("one")
	two, _ := a.engines.Spec("two")
	for _, c := range []struct {
		a, b EngineSpec
		both bool
	}{{one, two, true}, {one, own("x"), true}, {own("x"), one, true}, {own("x"), own("y"), false}} {
		if shareLock(c.a, c.b) == c.both {
			t.Errorf("%s and %s", c.a.ID, c.b.ID)
		}
	}
	if err := a.engines.Start(context.Background(), "one", nil); err != nil {
		t.Fatal(err)
	}
	if idle, busy := a.engines.inItsWay("two"); len(idle)+len(busy) != 0 {
		t.Errorf("in the way of the other: %v %v", idle, busy)
	}
	if final := talk(context.Background(), a, "two", "hello", "", newTalk()); final.Type != "done" {
		t.Fatalf("%+v", final)
	}
	both := func() {
		t.Helper()
		for _, id := range []string{"one", "two"} {
			if st, why := a.engines.StatusOf(id); st != "ready" {
				t.Errorf("%s: %s %s", id, st, why)
			}
		}
	}
	both()
	a.engines.Stop("two") // and with its button
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := a.engines.StartByHand(ctx, "two"); err != nil {
		t.Error(err)
	}
	both()
}

// InferSSD's cache fills as a model writes, up to half of the memory: what one that's up has yet to take isn't free.
func TestWhatABigModelHasYetToTakeIsntFree(t *testing.T) {
	a, _ := ssdApp(t) // half of its memory is 12 GB, and for one that may take that 19 have to be free
	dir := t.TempDir()
	for _, id := range []string{"one", "two"} {
		first := filepath.Join(dir, id+".gguf")
		writeFakeModel(t, first+".fake", fakeModel{})
		writeFakeModel(t, first, fakeModel{})
		if err := os.Truncate(first, 100<<30); err != nil { // it takes no room on the disk
			t.Fatal(err)
		}
		addSSD(a, ssdModel{ID: id, Name: id, First: first, Port: freePort(t), Context: 32768})
	}
	if err := a.engines.Start(context.Background(), "one", nil); err != nil {
		t.Fatal(err)
	}
	a.engines.mu.Lock()
	one, _ := a.engines.getLocked("one")
	ssd := one.spec.SSD
	a.engines.mu.Unlock()
	was, holds := engineHolds, int64(0)
	defer func() { engineHolds = was }()
	engineHolds = func(server int) int64 {
		if server <= 1 || !pidAlive(server) {
			t.Errorf("its server isn't %d", server)
		}
		return holds << 30
	}
	in := []string{"one"}
	for _, c := range []struct {
		free, holds int64
		idle        []string
	}{{20, 12, nil}, {20, 2, in}, {30, 2, nil}, {18, 20, in}, {20, 0, nil}} { // the last: it can't be told
		for _, own := range []*ssdEngine{ssd, nil} { // and one of theirs that InferSSD runs
			a.engines.mu.Lock()
			one.spec.SSD = own
			a.engines.mu.Unlock()
			holds = c.holds
			freeBesideEngineNow = func() (int64, bool) { return c.free << 30, true }
			if idle, busy := a.engines.inItsWay("two"); !slices.Equal(idle, c.idle) || busy != nil {
				t.Errorf("%d GB free beside one that holds %d (Chimera's own: %t): idle %q, at work %q", c.free, c.holds, own != nil, idle, busy)
			}
		}
	}
	a.engines.mu.Lock()
	one.spec.SSD = ssd
	a.engines.mu.Unlock()
}

// Each may take half of the memory. With no room for both, one that's picked as another is starting waits until that has
// answered, also when the other one began right after it had looked; one started with its button does so too. A step of
// another computer's goes back with the reason, unless the one that's up was only used by other computers and is idle.
func TestTwoBigModelsNeedRoomForBoth(t *testing.T) {
	a, p := ssdApp(t)
	freeBesideEngineNow = func() (int64, bool) { return 3 << 30, true } // ssdApp puts it back
	if err := p.Ready(context.Background(), nil); err != nil {
		t.Fatal(err)
	}
	ctx, dir := context.Background(), t.TempDir()
	for _, id := range []string{"one", "two", "three"} {
		addSSD(a, ssdModel{ID: id, Name: id, First: writeFakeModel(t, filepath.Join(dir, id+".gguf"), fakeModel{Measure: 1500}), Port: freePort(t), Context: 32768})
	}
	first := make(chan genEvent, 1)
	begin := func() { // a message to one, in another chat
		t.Helper()
		go func() { first <- talk(ctx, a, "one", "hello", "", newTalk()) }()
		soon(t, "one to begin", func() bool { return engineStatus(a, "one") != "stopped" })
	}
	const waits, stops = "Waiting for one, which is starting, so two can start…", "Stopping one, which is idle, so two can start…"
	inTurn := func(when string, final genEvent, said []string) {
		t.Helper()
		other := <-first
		if final.Type != "done" || other.Type != "done" || engineStatus(a, "one") != "stopped" || engineStatus(a, "two") != "ready" {
			t.Fatalf("%s: %+v, and one's %+v; one is %s, two %s", when, final, other, engineStatus(a, "one"), engineStatus(a, "two"))
		}
		if said != nil && !slices.Contains(said, stops) {
			t.Errorf("%s: %q", when, said)
		}
		a.engines.Stop("two")
	}

	begin()
	s := newTalk()
	final := talk(ctx, a, "two", "hello", "", s)
	inTurn("while one was starting", final, s.lines())
	if !slices.Contains(s.lines(), waits) {
		t.Errorf("%q", s.lines())
	}

	setStatus(a, "three", "stopping") // two waits for that, so it has looked at the others by then
	var said []string
	final = a.engines.Run(ctx, "two", []ChatMessage{{Role: "user", Content: "hello"}}, "", func(ev genEvent) {
		if ev.Type == "status" {
			said = append(said, ev.Reason)
			if engineStatus(a, "three") == "stopping" {
				setStatus(a, "three", "stopped")
				begin()
			}
		}
	})
	inTurn("one began right after it had looked", final, said)

	begin()
	if err := a.engines.StartByHand(ctx, "two"); err != nil {
		t.Fatal(err)
	}
	inTurn("its button", genEvent{Type: "done"}, nil)

	// Another computer's steps.
	a.engines.mu.Lock()
	for i := range a.engines.specs {
		a.engines.specs[i].Lend = true
	}
	a.engines.mu.Unlock()
	hub := newHandedBack(t)
	step := func(id string) failReq {
		return hub.run(t, a, &Assignment{StepID: id, Kind: "chat", Model: "two", Messages: []ChatMessage{{Role: "user", Content: "hello"}}})
	}
	back := failReq{Error: a.config().DeviceName + ": there's no room for two beside one", Retryable: true}
	wctx, stop := context.WithCancel(ctx)
	s = newTalk()
	go func() { first <- talk(wctx, a, "one", "slow", "", s) }()
	<-s.first
	if f := step("beside one at work"); f != back || engineStatus(a, "two") != "stopped" {
		t.Errorf("beside one at work here: %+v; two is %s", f, engineStatus(a, "two"))
	}
	stop()
	<-first
	if f := step("beside an idle one"); f != back || engineStatus(a, "one") != "ready" {
		t.Errorf("beside one that was used here: %+v; one is %s", f, engineStatus(a, "one"))
	}
	defer func(d time.Duration) { engineKeep = d }(engineKeep)
	engineKeep = 0
	if ev, _ := asLent(a, "one", "hello"); ev.Type != "done" {
		t.Fatalf("%+v", ev)
	}
	if f := step("after another computer's"); f != (failReq{}) || engineStatus(a, "one") != "stopped" || engineStatus(a, "two") != "ready" {
		t.Errorf("beside one that another computer left: %+v; one is %s, two %s", f, engineStatus(a, "one"), engineStatus(a, "two"))
	}
}

// Two first starts at once: one measures the computer, and the other waits for that instead of going without.
func TestTheSecondFirstStartWaitsForTheMeasuring(t *testing.T) {
	a, p := ssdApp(t)
	if err := p.Ready(context.Background(), nil); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	for _, id := range []string{"one", "two"} {
		addSSD(a, ssdModel{ID: id, Name: id, First: writeFakeModel(t, filepath.Join(dir, id+".gguf"), fakeModel{Measure: 3000}), Port: freePort(t), Context: 32768})
	}
	done := make(chan genEvent, 1)
	go func() { done <- talk(context.Background(), a, "one", "hello", "", newTalk()) }()
	soon(t, "the computer to be measured", func() bool { return lockedBy(p.profile() + ".lock") })
	s := newTalk()
	if final := talk(context.Background(), a, "two", "hello", "", s); final.Type != "done" {
		t.Fatalf("%+v", final)
	}
	if l := strings.Join(s.lines(), "\n"); !strings.Contains(l, "Waiting until this computer has been measured for another model… (") || strings.Contains(l, "measuring this computer, once") {
		t.Errorf("%s", l)
	}
	if final := <-done; final.Type != "done" {
		t.Errorf("%+v", final)
	}
}

// ---------- measuring ahead of time, and what it found ----------

func TestMeasuringAheadOfTime(t *testing.T) {
	a, p := ssdApp(t)
	first := writeFakeModel(t, filepath.Join(t.TempDir(), "m.gguf"), fakeModel{Measure: 800})
	if n := p.DriveSpeed(first); n != 0 {
		t.Errorf("not measured, and %.1f GB a second", n)
	}
	var lines []string
	if err := p.Measure(context.Background(), first, sayTo(&lines)); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(lines, "\n"), "Getting it ready: measuring this computer, once") {
		t.Errorf("%q", lines)
	}
	if n := p.DriveSpeed(first); n != 0 {
		t.Errorf("%.1f GB a second, before the program could say so", n)
	}
	soon(t, "the drive's speed", func() bool { return p.DriveSpeed(first) == 13.5 })
	asked := textLines(t, filepath.Join(p.root, "profiles.txt"))
	if len(asked) != 3 || asked[0] != "profile --model "+first || asked[1] != "done" || asked[2] != "profile --show --json --model "+first {
		t.Errorf("%q", asked)
	}
	for range 3 { // looked up once, till it measures again
		if n := p.DriveSpeed(first); n != 13.5 {
			t.Errorf("%.1f GB a second", n)
		}
	}
	profiles := func() []string { return textLines(t, filepath.Join(p.root, "profiles.txt")) }
	if n := len(profiles()); n != 3 {
		t.Errorf("asked %d times", n)
	}
	later := time.Now().Add(time.Minute) // it has measured something new: asked again, with a file though it's a folder that's meant
	if err := os.Chtimes(p.profile(), later, later); err != nil {
		t.Fatal(err)
	}
	soon(t, "it to be asked again", func() bool { p.DriveSpeed(filepath.Dir(first)); return len(profiles()) > 3 })
	if l := profiles()[3]; l != "profile --show --json --model "+p.program() {
		t.Errorf("asked with %q", l)
	}
	soon(t, "its answer", func() bool { p.mu.Lock(); defer p.mu.Unlock(); return len(p.asking) == 0 })
	if n := p.DriveSpeed(first); n != 13.5 {
		t.Errorf("then %.1f GB a second", n)
	}

	// The page asks for folders too, and for ones that aren't there yet. The program would go through all of a
	// folder it's given, a whole drive if that's what it is, so it's given a file there instead.
	other := t.TempDir()
	if on := p.fileOn(filepath.Join(other, "none", "x.gguf")); on != p.program() {
		t.Errorf("on the drive Chimera's data is on: %q", on)
	}
	if on := p.fileOn(first); on != first {
		t.Errorf("a model's own file: %q", on)
	}
	elsewhere := NewInferSSD(nil, filepath.Join(other, "nothing here")) // on a drive that isn't Chimera's, as it were
	if on := elsewhere.fileOn(filepath.Dir(first)); filepath.Dir(on) != filepath.Dir(first) {
		t.Errorf("a file beside it: %q", on)
	}
	if on := elsewhere.fileOn(other); on != "" {
		t.Errorf("an empty folder: %q", on)
	}
	for _, none := range []string{"/Volumes/A drive that isn't here/models/m.gguf", "/dev"} {
		if on := p.fileOn(none); on != "" || p.DriveSpeed(none) != 0 {
			t.Errorf("%s: %q", none, on)
		}
	}

	// Nothing is measured while something works here, nor twice at once.
	before := len(profiles())
	a.charactersTurn <- struct{}{}
	if err := p.Measure(context.Background(), first, nil); err != errSSDBusy {
		t.Errorf("while something works: %v", err)
	}
	<-a.charactersTurn
	p.measure = func() {} // one that's about to begin
	if err := p.Measure(context.Background(), first, nil); err != errMeasuring {
		t.Errorf("beside another: %v", err)
	}
	p.measure = nil
	start := leaveBehind(t, p.profile()+".lock", "/a/model's/first/start")
	if err := p.Measure(context.Background(), first, nil); err != errMeasuring {
		t.Errorf("while a model's first start measures: %v", err)
	}
	_ = start.Process.Kill()
	soon(t, "that one to end", func() bool { return !lockedBy(p.profile() + ".lock") })
	if n := len(profiles()); n != before {
		t.Errorf("the program was started for nothing: %q", profiles()[before:])
	}
	writeFakeModel(t, first, fakeModel{Measure: 60000})
	done := make(chan error, 1)
	begin := func(ctx context.Context) {
		n := len(textLines(t, filepath.Join(p.root, "profiles.txt")))
		go func() { done <- p.Measure(ctx, first, nil) }()
		soon(t, "the measuring to begin", func() bool {
			return len(textLines(t, filepath.Join(p.root, "profiles.txt"))) > n && lockedBy(p.profile()+".lock")
		})
	}
	ended := func(what string, want error) {
		t.Helper()
		select {
		case err := <-done:
			if err != want {
				t.Errorf("%s: %v", what, err)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("%s: it went on", what)
		}
		if left := leftOver(p); len(left) > 0 {
			t.Errorf("%s: left %q", what, left)
		}
	}
	begin(context.Background())
	if err := p.Measure(context.Background(), first, nil); err != errMeasuring {
		t.Errorf("twice at once: %v", err)
	}
	a.charactersTurn <- struct{}{} // work begins
	ended("work that begins", errSSDBusy)
	<-a.charactersTurn

	ctx, stop := context.WithCancel(context.Background())
	begin(ctx)
	stop()
	ended("called off", context.Canceled)

	// A model's start calls it off, and then measures itself what it needs.
	addSSD(a, ssdModel{ID: "m", Name: "M", First: first, Port: freePort(t), Context: 32768})
	begin(context.Background())
	lines = nil
	if err := a.engines.Start(context.Background(), "m", sayTo(&lines)); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(strings.Join(lines, "\n"), "Waiting until this computer has been measured") { // it's gone before that's looked at
		t.Errorf("%q", lines)
	}
	a.engines.Stop("m")
	ended("a start", errSSDBusy)

	begin(context.Background())
	close(a.quit)
	ended("Chimera quitting", errSSDBusy)
	a.quit = make(chan struct{})
}

func TestWhatADriveTestLeftGoes(t *testing.T) {
	a, _ := ssdApp(t)
	dir := t.TempDir()
	first := writeFakeModel(t, filepath.Join(dir, "m.gguf"), fakeModel{})
	addSSD(a, ssdModel{ID: "m", Name: "M", First: first, Port: freePort(t), Context: 32768})
	gone := exec.Command("/usr/bin/true")
	if err := gone.Run(); err != nil {
		t.Fatal(err)
	}
	left := filepath.Join(dir, fmt.Sprintf(".inferssd-drive-test-%d-abc", gone.Process.Pid))
	going := filepath.Join(dir, fmt.Sprintf(".inferssd-drive-test-%d-abc", os.Getpid()))
	mine := filepath.Join(dir, "inferssd-drive-test-notes.txt")
	for _, f := range []string{left, going, mine} {
		if err := os.WriteFile(f, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := a.engines.Start(context.Background(), "m", nil); err != nil {
		t.Fatal(err)
	}
	if fileExists(left) || !fileExists(going) || !fileExists(mine) {
		t.Errorf("what was left: %v, one in use: %v, a file of the person's: %v", fileExists(left), fileExists(going), fileExists(mine))
	}
}

func TestForgettingAModel(t *testing.T) {
	a, p := ssdApp(t)
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "b"), 0o755); err != nil {
		t.Fatal(err)
	}
	one := writeFakeModel(t, filepath.Join(dir, "Big-00001-of-00003.gguf"), fakeModel{})
	same := writeFakeModel(t, filepath.Join(dir, "b", "Big-00001-of-00003.gguf"), fakeModel{})
	other := writeFakeModel(t, filepath.Join(dir, "other.GGUF"), fakeModel{})
	for id, first := range map[string]string{"one": one, "same": same, "other": other} {
		addSSD(a, ssdModel{ID: id, Name: id, First: first, Port: freePort(t), Context: 32768})
	}
	kept := func(what, stem string) string { return filepath.Join(p.caches(), what, stem, "x.prompt") }
	for _, f := range []string{kept("prompts", "Big"), kept("prefix-cache", "Big"), kept("prompts", "other")} {
		if err := os.MkdirAll(filepath.Dir(f), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(f, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, id := range []string{"one", "other"} {
		if err := a.engines.Start(context.Background(), id, nil); err != nil {
			t.Fatal(err)
		}
		a.engines.Stop(id)
	}
	p.Forget(one)
	soon(t, "its folder to go", func() bool { return !fileExists(p.runHome("one")) })
	if !fileExists(kept("prompts", "Big")) {
		t.Error("another model with the same name keeps its chats there")
	}
	p.Forget(same)
	if fileExists(kept("prompts", "Big")) || fileExists(kept("prefix-cache", "Big")) || !fileExists(kept("prompts", "other")) || !fileExists(p.runHome("other")) {
		t.Error("what went isn't what belonged to it")
	}
	moved := "" // from one drive to another: its chats were in the same place all along
	for _, drive := range []string{"b", "c"} {
		moved = filepath.Join(dir, drive, "Moved.gguf")
		p.Spec(ssdModel{ID: "moved", Name: "Moved", First: moved})
	}
	if err := errors.Join(os.MkdirAll(filepath.Dir(kept("prompts", "Moved")), 0o755), os.WriteFile(kept("prompts", "Moved"), []byte("x"), 0o644)); err != nil {
		t.Fatal(err)
	}
	p.Forget(moved)
	if fileExists(kept("prompts", "Moved")) || len(p.ids) != 1 {
		t.Errorf("one that was moved keeps its chats: %v", p.ids)
	}
	for _, first := range []string{"", "/", "..", "/x/...gguf", "-00001-of-00002.gguf"} { // nothing that isn't a model's name reaches a folder above
		p.Forget(first)
	}
	if !fileExists(kept("prompts", "other")) {
		t.Error("a name that isn't one took it all")
	}
}

// One that's taken off, added again and started at once: what's removed of it in the background is never the new
// one's, whose server takes a moment before it holds its lock.
func TestAModelTakenOffAndAddedAgainAtOnce(t *testing.T) {
	a, p := ssdApp(t)
	first := writeFakeModel(t, filepath.Join(t.TempDir(), "m.gguf"), fakeModel{})
	spec := p.Spec(ssdModel{ID: "m", Name: "M", First: first, Port: freePort(t), Context: 32768})
	lock := filepath.Join(p.runHome("m"), "state", "runtime.lock")
	left := leaveBehind(t, lock, filepath.Join(p.dir(), "python", "bin", "python3"), "-m", "x", filepath.Join(p.runHome("m"), "state", "runs", "0a1b", "runtime.json"))
	p.Forget(first)
	a.engines.changed()

	spec = p.Spec(ssdModel{ID: "m", Name: "M", First: first, Port: spec.Port, Context: 32768})
	time.AfterFunc(700*time.Millisecond, func() { _ = left.Process.Kill() })
	if err := spec.SSD.before(context.Background(), &spec, nil); err != nil {
		t.Fatal(err)
	}
	mark := filepath.Join(p.runHome("m"), "its first file")
	if err := os.WriteFile(mark, []byte("x"), 0o644); err != nil {
		t.Fatalf("its folder was taken away as it started: %v", err)
	}
	time.Sleep(700 * time.Millisecond)
	if !fileExists(mark) {
		t.Error("its folder was taken away once it had started")
	}
	// Left alone, all of it goes.
	p.Forget(first)
	soon(t, "its folder to go", func() bool { return !fileExists(p.runHome("m")) })
}

// A big model whose port another program had as it started has another one: it's asked there, not that program.
func TestABigModelIsAskedAtThePortItHas(t *testing.T) {
	a, _ := ssdApp(t)
	var asked atomic.Int32
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/slots" {
			http.NotFound(w, r)
			return
		}
		asked.Add(1)
		_, _ = w.Write([]byte(`[{"is_processing":true}]`)) // at work, on something of its own
	}))
	defer other.Close()
	addSSD(a, ssdModel{ID: "m", Name: "Big One", First: writeFakeModel(t, filepath.Join(t.TempDir(), "m.gguf"), fakeModel{}), Port: other.Listener.Addr().(*net.TCPAddr).Port, Context: 32768})
	if final := talk(context.Background(), a, "m", "hello", "", newTalk()); final.Type != "done" {
		t.Fatalf("%+v", final)
	}
	if uses := a.engines.inUse("m"); uses || asked.Load() != 0 {
		t.Errorf("used by somebody: %v; the other program was asked %d times", uses, asked.Load())
	}
}
