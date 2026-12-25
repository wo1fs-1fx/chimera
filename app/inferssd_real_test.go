//go:build !windows

package main

// These run the real InferSSD, on the GPU, with models of 7 MB made here (one of 1.4 GB). They need the packed
// file the Mac app carries (packaging/inferssd.sh makes it and prints where it is), and what InferSSD measured of
// this computer, which takes minutes, so it's measured once and kept in a file:
//
//	export CHIMERA_TEST_INFERSSD=<the folder it's in> CHIMERA_TEST_INFERSSD_MACHINE=<a file to keep it in>
//	CHIMERA_TEST_MEASURE=1 go test -count=1 -v -timeout 20m -run '^TestMeasuringForReal$' .
//	CHIMERA_TEST_DISK=1 go test -count=1 -v -timeout 20m -run ForReal .

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

// realSSD is an app in a data folder with a difficult name, whose program has the real InferSSD beside it.
func realSSD(t *testing.T) (*App, *InferSSD, string) {
	t.Helper()
	from := os.Getenv("CHIMERA_TEST_INFERSSD")
	if from == "" {
		t.Skip("needs the packed InferSSD: CHIMERA_TEST_INFERSSD=<the folder it's in>")
	}
	dir := t.TempDir()
	for _, d := range []string{"home", "tmp", "app", "models"} {
		if err := os.Mkdir(filepath.Join(dir, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("HOME", filepath.Join(dir, "home"))
	t.Setenv("TMPDIR", filepath.Join(dir, "tmp"))
	backups := outOfBackups
	outOfBackups = func(string) {}
	t.Cleanup(func() { outOfBackups = backups })
	a := NewApp(filepath.Join(dir, "Zoë's data"), 0, 0, "http://127.0.0.1:1")
	a.sys.RAMGB = 8 // so it gets 4 GB, not half of this computer
	p := a.ssd.(*InferSSD)
	p.exe = filepath.Join(dir, "app", "chimera")
	pack, err := os.ReadFile(filepath.Join(from, p.pins.packName()))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "app", p.pins.packName()), pack, 0o644); err != nil {
		t.Fatal(err)
	}
	if m := os.Getenv("CHIMERA_TEST_INFERSSD_MACHINE"); m != "" {
		b, err := os.ReadFile(m)
		if err == nil {
			err = os.MkdirAll(filepath.Dir(p.profile()), 0o755)
		}
		if err == nil {
			err = os.WriteFile(p.profile(), b, 0o644)
		}
		if err != nil && !os.IsNotExist(err) { // not measured yet
			t.Fatal(err)
		}
	}
	t.Cleanup(func() {
		a.engines.StopAll()
		if left := leftOver(p); len(left) > 0 {
			t.Errorf("left running: %q", left)
		}
	})
	return a, p, filepath.Join(dir, "models")
}

// leftOver is what still runs from an InferSSD's folder.
func leftOver(p *InferSSD) (out []string) {
	for _, l := range strings.Split(programLines(), "\n") {
		if strings.Contains(l, p.root) || strings.Contains(l, realDir(p.root)) {
			out = append(out, l)
		}
	}
	return out
}

// addSSD gives the app a big model of its own, as its store does (bigmodels.go).
func addSSD(a *App, m ssdModel) EngineSpec {
	spec := a.ssd.Spec(m)
	a.engines.mu.Lock()
	defer a.engines.mu.Unlock()
	a.engines.reloadLocked() // so that nothing has it made again right after, without this one
	a.engines.specs = append(a.engines.specs, spec)
	return spec
}

// tinyTemplate is a chat template that shows what thinking it was asked for.
const tinyTemplate = `{%- for m in messages %}{{ m.role }}: {{ m.content }}{{ "\n" }}{%- endfor %}` +
	`{%- if enable_thinking is defined and not enable_thinking %}[off]{% else %}` +
	`{%- set effort = reasoning_effort|default('high') %}{%- if effort not in ('low', 'medium', 'high') %}{{ raise_exception('no such effort') }}{% endif %}[thinks: {{ effort }}]{% endif %}`

// replyTalk gathers what a reply says as it goes.
type replyTalk struct {
	mu     sync.Mutex
	status []string
	words  strings.Builder
	first  chan struct{} // closed at the first word
	once   sync.Once
}

func newTalk() *replyTalk { return &replyTalk{first: make(chan struct{})} }

func (s *replyTalk) event(e genEvent) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if e.Type == "status" && (len(s.status) == 0 || s.status[len(s.status)-1] != e.Reason) {
		s.status = append(s.status, e.Reason)
	}
	if e.Content != "" || e.Thinking != "" {
		s.words.WriteString(e.Content + e.Thinking)
		s.once.Do(func() { close(s.first) })
	}
}

func (s *replyTalk) lines() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.status)
}

// talk has an engine answer one message, without Chimera's note and tools: the tiny model's window is small.
func talk(ctx context.Context, a *App, id, text, level string, s *replyTalk) genEvent {
	bare := ""
	return a.engines.RunWith(ctx, id, []ChatMessage{{Role: "user", Content: text}}, engineRun{Thinking: level, Note: &bare, NoTools: true}, s.event)
}

func TestABigModelRunsForReal(t *testing.T) {
	a, p, models := realSSD(t)
	first := filepath.Join(models, "Tiny Zoë's.gguf")
	makeTinyModel(t, first, tinyTemplate, 1)

	began := time.Now()
	f, err := p.Facts(context.Background(), first)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("unpacked and read the model's headers in %.1f s: %+v", time.Since(began).Seconds(), f)
	if f.Kind != "muse-spark" || f.Context != 32768 || f.Experts == 0 || f.PerToken == 0 || !slices.Equal(f.Thinking, []string{"off", "low", "medium", "high"}) || f.DefaultLevel != "medium" {
		t.Errorf("facts: %+v", f)
	}
	spec := addSSD(a, ssdModel{ID: "tiny", Name: "Tiny", First: first, Port: 26840, Context: 8192, MaxTokens: 4096, Thinking: f.Thinking, DefaultThinking: f.DefaultLevel})
	t.Logf("%q %q", spec.Command, spec.Env)

	ask := func(text, level string) (genEvent, *replyTalk) {
		s := newTalk()
		return talk(context.Background(), a, "tiny", text, level, s), s
	}
	began = time.Now()
	final, s := ask("hello", "low")
	t.Logf("the first reply after %.1f s, %d tokens: %q", time.Since(began).Seconds(), final.Tokens, s.lines())
	if final.Type != "done" {
		t.Fatalf("%+v", final)
	}
	// What each level comes to, as the server writes the chat with this model's template.
	for level, want := range map[string]string{"off": "[off]", "low": "[thinks: low]", "medium": "[thinks: medium]", "high": "[thinks: high]"} {
		body := map[string]any{"messages": []map[string]string{{"role": "user", "content": "hi"}}}
		spec.thinkingFields(level, body)
		b, _ := json.Marshal(body)
		res, err := http.Post(fmt.Sprintf("http://127.0.0.1:%d/apply-template", spec.SSD.port(0)), "application/json", strings.NewReader(string(b)))
		if err != nil {
			t.Fatal(err)
		}
		got, _ := io.ReadAll(res.Body)
		res.Body.Close()
		if !strings.Contains(string(got), want) {
			t.Errorf("%s: %s gave %s", level, b, got)
		}
	}

	// Stop in the middle of a reply, then stop the engine at once.
	s = newTalk()
	ctx, stop := context.WithCancel(context.Background())
	done := make(chan genEvent, 1)
	go func() { done <- talk(ctx, a, "tiny", "tell me a long story", "off", s) }()
	<-s.first
	began = time.Now()
	stop()
	final = <-done
	t.Logf("stopped a reply in %.2f s: %s, %d characters", time.Since(began).Seconds(), final.Type, s.words.Len())
	began = time.Now()
	s = newTalk()
	go func() { done <- talk(context.Background(), a, "tiny", "tell me a long story", "off", s) }()
	<-s.first
	began = time.Now()
	a.engines.Stop("tiny")
	took := time.Since(began)
	t.Logf("stopped the engine in the middle of a reply in %.2f s; the reply: %+v", took.Seconds(), <-done)
	if took > 5*time.Second {
		t.Errorf("stopping took %s", took)
	}
	if left := leftOver(p); len(left) > 0 {
		t.Errorf("left after a stop: %q", left)
	}

	// Its second start, and what it leaves of the program's own files.
	began = time.Now()
	if err := a.engines.Start(context.Background(), "tiny", nil); err != nil {
		t.Fatal(err)
	}
	t.Logf("started again in %.1f s", time.Since(began).Seconds())
	files, err := p.filesIn(p.dir())
	if err == nil {
		err = checkPinned(context.Background(), p.dir(), files, true)
	}
	if err != nil {
		t.Errorf("running it changed the program's own folder: %v", err)
	}
	home, _ := os.ReadDir(os.Getenv("HOME"))
	if len(home) > 0 {
		t.Errorf("it wrote into the home folder: %v", home)
	}
}

func TestTwoBigModelsRunAtOnceForReal(t *testing.T) {
	a, p, models := realSSD(t)
	if !fileExists(p.profile()) {
		t.Skip("needs CHIMERA_TEST_INFERSSD_MACHINE: measuring takes minutes")
	}
	for i, id := range []string{"one", "two"} {
		first := filepath.Join(models, id+".gguf")
		makeTinyModel(t, first, "", int64(i+1))
		addSSD(a, ssdModel{ID: id, Name: id, First: first, Port: 26842, Context: 4096, MaxTokens: 400}) // the same port: the second takes another
	}
	a.sys.RAMGB = 64 // room for both
	var wg sync.WaitGroup
	for _, id := range []string{"one", "two"} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			s := newTalk()
			if final := talk(context.Background(), a, id, "hello", "", s); final.Type != "done" {
				t.Errorf("%s: %+v (%q)", id, final, s.lines())
			}
		}()
	}
	wg.Wait()
	ports := map[int]bool{}
	for _, v := range a.engines.Views() {
		port := (&ssdEngine{p: p, id: v.ID}).port(0)
		ports[port] = true
		if v.Status != "ready" {
			t.Errorf("%s: %s %s", v.ID, v.Status, v.Error)
		}
		res, err := http.Get(fmt.Sprintf("http://127.0.0.1:%d/props", port))
		if err != nil {
			t.Fatal(err)
		}
		var props struct {
			Model string `json:"model_path"`
		}
		if err := json.NewDecoder(res.Body).Decode(&props); err != nil || filepath.Base(props.Model) != v.ID+".gguf" {
			t.Errorf("on %s's port is %q (%v)", v.ID, props.Model, err)
		}
		res.Body.Close()
	}
	if len(ports) != 2 {
		t.Errorf("both on one port: %v", ports)
	}
	if n := len(leftOver(p)); n < 8 {
		t.Errorf("%d programs run, not two models' four each", n)
	}
}

func TestNothingOfABigModelOutlivesChimeraForReal(t *testing.T) {
	a, p, models := realSSD(t)
	if !fileExists(p.profile()) {
		t.Skip("needs CHIMERA_TEST_INFERSSD_MACHINE: measuring takes minutes")
	}
	first := filepath.Join(models, "tiny.gguf")
	makeTinyModel(t, first, "", 1)
	addSSD(a, ssdModel{ID: "tiny", Name: "Tiny", First: first, Port: 26845, Context: 4096, MaxTokens: 400})
	if err := a.engines.Start(context.Background(), "tiny", nil); err != nil {
		t.Fatal(err)
	}
	a.engines.mu.Lock()
	e := a.engines.engines["tiny"]
	pid, watch := e.cmd.Process.Pid, e.watch
	a.engines.mu.Unlock()
	gone := func(what string) {
		t.Helper()
		began, n := time.Now(), len(leftOver(p))
		for len(leftOver(p)) > 0 && time.Since(began) < 20*time.Second {
			time.Sleep(20 * time.Millisecond)
		}
		t.Logf("%s: %d programs, gone after %.2f s", what, n, time.Since(began).Seconds())
		if left := leftOver(p); len(left) > 0 {
			t.Errorf("%s: still there: %q", what, left)
		}
	}
	if n := len(leftOver(p)); n < 4 {
		t.Errorf("%d programs run, not four", n)
	}
	_ = syscall.Kill(-pid, syscall.SIGKILL) // its first program alone, and nobody is left to be told
	watch.stop()
	gone("its first program killed")
	if err := a.engines.Start(context.Background(), "tiny", nil); err != nil { // and it starts again at once
		t.Fatal(err)
	}
	a.engines.Stop("tiny")

	// A Chimera of its own, killed while a reply is written and while it's idle.
	for _, say := range []string{"tell me a long story", ""} {
		cmd := exec.Command(os.Args[0], "-test.run=^TestChimeraAloneForReal$", "--", "chimera-alone", a.dataDir, p.exe, first, say)
		cmd.Stderr = os.Stderr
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
		if n := len(leftOver(p)); n < 4 {
			t.Errorf("%d programs run, not four", n)
		}
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		gone(fmt.Sprintf("Chimera killed (writing: %v)", say != ""))
	}
}

// TestChimeraAloneForReal is a Chimera of its own, for the test above to kill.
func TestChimeraAloneForReal(t *testing.T) {
	args := flag.Args()
	if len(args) < 5 || args[0] != "chimera-alone" {
		t.Skip("only runs as another Chimera for the other tests")
	}
	a := NewApp(args[1], 0, 0, "http://127.0.0.1:1")
	a.sys.RAMGB = 8
	a.ssd.(*InferSSD).exe = args[2]
	addSSD(a, ssdModel{ID: "tiny", Name: "Tiny", First: args[3], Port: 26846, Context: 4096, MaxTokens: 4000})
	if err := a.engines.Start(context.Background(), "tiny", nil); err != nil {
		t.Fatal(err)
	}
	if args[4] != "" {
		s := newTalk()
		go talk(context.Background(), a, "tiny", args[4], "", s)
		<-s.first
	}
	fmt.Print("x")
	time.Sleep(time.Minute)
}

// Left alone it stops by itself, quitting takes it along while it writes, and once it's taken off nothing of its
// runs and its chats is left.
func TestAnIdleStopQuittingAndForgettingForReal(t *testing.T) {
	a, p, models := realSSD(t)
	if !fileExists(p.profile()) {
		t.Skip("needs CHIMERA_TEST_INFERSSD_MACHINE: measuring takes minutes")
	}
	first := filepath.Join(models, "tiny.gguf")
	makeTinyModel(t, first, "", 1)
	addSSD(a, ssdModel{ID: "tiny", Name: "Tiny", First: first, Port: 26847, Context: 4096, MaxTokens: 4000})
	if final := talk(context.Background(), a, "tiny", "hello", "", newTalk()); final.Type != "done" {
		t.Fatalf("%+v", final)
	}
	a.engines.mu.Lock()
	a.engines.engines["tiny"].lastUsed = time.Now().Add(-21 * time.Minute)
	a.engines.mu.Unlock()
	go a.engines.idleLoop()
	soon(t, "the idle one to stop", func() bool { st, _ := a.engines.StatusOf("tiny"); return st == "stopped" })
	soon(t, "all of it to end", func() bool { return len(leftOver(p)) == 0 })

	s, done := newTalk(), make(chan genEvent, 1)
	go func() { done <- talk(context.Background(), a, "tiny", "tell me a long story", "", s) }()
	<-s.first
	a.Quit()
	began := time.Now()
	a.Shutdown()
	took := time.Since(began)
	t.Logf("quit in the middle of a reply in %.2f s; the reply: %+v", took.Seconds(), <-done)
	if left := leftOver(p); len(left) > 0 || took > 5*time.Second {
		t.Errorf("quitting took %s and left %q", took, left)
	}

	kept, _ := filepath.Glob(filepath.Join(strings.ReplaceAll(p.caches(), "[", "\\["), "*", ssdStem(first)))
	t.Logf("what it kept of its chats: %q", kept)
	p.Forget(first)
	soon(t, "its folder to go", func() bool { return !fileExists(p.runHome("tiny")) })
	for _, k := range kept {
		if fileExists(k) {
			t.Errorf("%s stayed", k)
		}
	}
}

// Files that aren't whole models, and other trouble: what InferSSD makes of each, and what the person is told.
func TestWhatABrokenModelSaysForReal(t *testing.T) {
	a, p, models := realSSD(t)
	if !fileExists(p.profile()) {
		t.Skip("needs CHIMERA_TEST_INFERSSD_MACHINE: measuring takes minutes")
	}
	whole := filepath.Join(models, "whole.gguf")
	makeTinyModel(t, whole, "", 1)
	b, err := os.ReadFile(whole)
	if err != nil {
		t.Fatal(err)
	}
	other := []byte(strings.Replace(string(b), "muse-spark", "nosuch-one", -1))
	for name, c := range map[string]struct {
		data          []byte
		facts, starts string
	}{
		"cut":      {b[:len(b)/2], "isn't complete", "its model's file isn't complete"},
		"head":     {b[:300], "can't read this file", "InferSSD can't read its model's file"},
		"words":    {[]byte("just some words\n"), "can't read this file", "InferSSD can't read its model's file"},
		"empty":    {nil, "can't read this file", "InferSSD can't read its model's file"},
		"unknown":  {other, "doesn't know this kind of model yet (nosuch-one)", "InferSSD doesn't know this kind of model yet (nosuch-one)"},
		"template": {b, "", ""},
	} {
		first := filepath.Join(models, name+".gguf")
		if err := os.WriteFile(first, c.data, 0o644); err != nil {
			t.Fatal(err)
		}
		_, err := p.Facts(context.Background(), first)
		if got := fmt.Sprint(err); c.facts == "" && err != nil || !strings.Contains(got, c.facts) {
			t.Errorf("%s: its facts: %s", name, got)
		}
		if c.starts == "" {
			continue
		}
		addSSD(a, ssdModel{ID: name, Name: "Tiny", First: first, Port: 26850, Context: 4096, MaxTokens: 400})
		err = a.engines.Start(context.Background(), name, nil)
		t.Logf("%s: %v", name, err)
		if got := fmt.Sprint(err); !strings.Contains(got, c.starts) {
			t.Errorf("%s: its start: %s", name, got)
			log, _ := os.ReadFile(filepath.Join(a.engines.logs, name+".log"))
			t.Logf("%s", log)
		}
	}
}

// Measuring ahead of time, with a model big enough to try its drive with (1.4 GB, made here): how long it takes,
// what it finds, and that the model's first start is quick after it.
func TestMeasuringForReal(t *testing.T) {
	if os.Getenv("CHIMERA_TEST_MEASURE") != "1" {
		t.Skip("CHIMERA_TEST_MEASURE=1 has the computer measured, which takes minutes")
	}
	a, p, models := realSSD(t)
	first := filepath.Join(models, "Bigger.gguf")
	makeExpertModel(t, first, "", 1, 1024, 64, 12)
	if st, err := os.Stat(first); err != nil || st.Size() < 1<<30 {
		t.Fatalf("%v %v", st, err)
	}
	_ = os.Remove(p.profile())
	var lines []string
	ctx, stop := context.WithCancel(context.Background())
	time.AfterFunc(12*time.Second, stop)
	began := time.Now()
	err := p.Measure(ctx, first, func(s string) { lines = append(lines, s) })
	t.Logf("called off after %.2f s: %v; %q", time.Since(began).Seconds(), err, lines)
	if err != context.Canceled || time.Since(began) > 25*time.Second || len(leftOver(p)) > 0 || fileExists(p.profile()) {
		t.Errorf("left: %q", leftOver(p))
	}
	began = time.Now()
	if err := p.Measure(context.Background(), first, nil); err != nil {
		t.Fatal(err)
	}
	t.Logf("measured in %.0f s", time.Since(began).Seconds())
	if m := os.Getenv("CHIMERA_TEST_INFERSSD_MACHINE"); m != "" { // for the other tests
		b, err := os.ReadFile(p.profile())
		if err == nil {
			err = os.WriteFile(m, b, 0o644)
		}
		if err != nil {
			t.Error(err)
		}
	}
	began = time.Now()
	n := p.DriveSpeed(first)
	for n == 0 && time.Since(began) < 20*time.Second {
		time.Sleep(50 * time.Millisecond)
		n = p.DriveSpeed(first)
	}
	t.Logf("the drive: %.1f GB a second, known %.2f s after it was asked", n, time.Since(began).Seconds())
	if n < 0.3 || n > 100 {
		t.Errorf("%.2f GB a second", n)
	}
	addSSD(a, ssdModel{ID: "bigger", Name: "Bigger", First: first, Port: 26849, Context: 32768, MaxTokens: 400})
	s := newTalk()
	began = time.Now()
	final := talk(context.Background(), a, "bigger", "hello", "", s)
	t.Logf("its first reply after %.1f s: %s, %d tokens; %q", time.Since(began).Seconds(), final.Type, final.Tokens, s.lines())
	if strings.Contains(strings.Join(s.lines(), "\n"), "measuring") {
		t.Error("it was measured again")
	}
	if entries, _ := filepath.Glob(filepath.Join(models, ".*")); len(entries) > 0 {
		t.Errorf("left beside the model: %q", entries)
	}
}

// The drive with Chimera's data fills up while a model runs. Its server ends, and one of its programs would
// stay for good, keeping every later start out.
func TestAFullDriveForReal(t *testing.T) {
	if os.Getenv("CHIMERA_TEST_DISK") != "1" {
		t.Skip("CHIMERA_TEST_DISK=1 makes a small disk image and fills it")
	}
	a, p, models := realSSD(t)
	if !fileExists(p.profile()) {
		t.Skip("needs CHIMERA_TEST_INFERSSD_MACHINE: measuring takes minutes")
	}
	dir := t.TempDir()
	image, mount := filepath.Join(dir, "small.sparseimage"), filepath.Join(dir, "small")
	if err := os.Mkdir(mount, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"create", "-quiet", "-size", "1800m", "-type", "SPARSE", "-fs", "APFS", "-volname", "small", image},
		{"attach", "-quiet", "-nobrowse", "-noautoopen", "-mountpoint", mount, image}} {
		if out, err := exec.Command("/usr/bin/hdiutil", args...).CombinedOutput(); err != nil {
			t.Fatalf("hdiutil %s: %v %s", args[0], err, out)
		}
	}
	t.Cleanup(func() {
		a.engines.StopAll()
		if out, err := exec.Command("/usr/bin/hdiutil", "detach", "-quiet", "-force", mount).CombinedOutput(); err != nil {
			t.Errorf("detach: %v %s", err, out)
		}
	})
	machine, err := os.ReadFile(p.profile())
	if err != nil {
		t.Fatal(err)
	}
	p.root = filepath.Join(mount, "inferssd")
	if err := os.MkdirAll(filepath.Dir(p.profile()), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p.profile(), machine, 0o644); err != nil {
		t.Fatal(err)
	}
	first := filepath.Join(models, "tiny.gguf")
	makeTinyModel(t, first, "", 1)
	addSSD(a, ssdModel{ID: "tiny", Name: "Tiny", First: first, Port: 26848, Context: 8192, MaxTokens: 6000})
	if err := a.engines.Start(context.Background(), "tiny", nil); err != nil {
		t.Fatal(err)
	}
	fill := filepath.Join(mount, "fill")
	f, err := os.Create(fill)
	if err != nil {
		t.Fatal(err)
	}
	for b := make([]byte, 1<<20); err == nil; {
		_, err = f.Write(b)
	}
	for b := make([]byte, 4096); ; {
		if _, err = f.Write(b); err != nil {
			break
		}
	}
	f.Close()
	t.Logf("filled: %v; %d bytes free", err, freeBytesAt(p.root))
	for i := range 3 {
		s := newTalk()
		began := time.Now()
		final := talk(context.Background(), a, "tiny", fmt.Sprintf("%d ", i)+strings.Repeat("some other words ", 200), "", s)
		st, why := a.engines.StatusOf("tiny")
		t.Logf("a reply on the full drive after %.1f s: %s %q; the engine: %s %q; %q", time.Since(began).Seconds(), final.Type, final.Error, st, why, s.lines())
	}
	began := time.Now()
	a.engines.Stop("tiny")
	t.Logf("stopped after %.1f s", time.Since(began).Seconds())
	if left := leftOver(p); len(left) > 0 {
		t.Errorf("left: %q", left)
	}
	err = a.engines.Start(context.Background(), "tiny", nil)
	if err == nil || !strings.Contains(err.Error(), "is nearly full (") {
		t.Errorf("a start on the full drive: %v", err)
	}
	if err := os.Remove(fill); err != nil {
		t.Fatal(err)
	}
	for begun := time.Now(); freeBytesAt(p.root) < ssdRoom && time.Since(begun) < 20*time.Second; {
		time.Sleep(200 * time.Millisecond)
	}
	if final := talk(context.Background(), a, "tiny", "hello", "", newTalk()); final.Type != "done" {
		t.Errorf("with room again: %+v", final)
	}
}
