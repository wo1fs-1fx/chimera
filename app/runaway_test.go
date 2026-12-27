package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// madeUpMemory is a computer's memory as a test wants it, 100 bytes in all.
type madeUpMemory struct {
	out   atomic.Int64
	short atomic.Bool
	holds sync.Map // by process group; 90 for the ones that aren't in it
}

func newMadeUpMemory(t *testing.T) *madeUpMemory {
	nobodyLooks := func() {
		t.Helper()
		for until := time.Now().Add(5 * time.Second); ; time.Sleep(2 * time.Millisecond) {
			hogs.Lock()
			n, looking := len(hogs.list), hogs.looking
			hogs.Unlock()
			if !looking && n == 0 {
				return
			}
			if time.Now().After(until) {
				t.Fatalf("%d programs are still watched", n)
			}
		}
	}
	nobodyLooks()
	m := &madeUpMemory{}
	read, holds, look := readMemory, groupHolds, hogLook
	readMemory = func() (memoryRead, bool) { return memoryRead{100, m.out.Load(), m.short.Load()}, true }
	groupHolds = func(group int) int64 {
		if n, ok := m.holds.Load(group); ok {
			return int64(n.(int))
		}
		return 90
	}
	hogLook = 5 * time.Millisecond
	t.Cleanup(func() { nobodyLooks(); readMemory, groupHolds, hogLook = read, holds, look })
	return m
}

// fillsUp does something that starts a program, which then takes all the memory there is.
func (m *madeUpMemory) fillsUp(do func()) {
	m.out.Store(0)
	m.short.Store(false)
	done := make(chan struct{})
	go func() {
		for {
			hogs.Lock()
			n := len(hogs.list)
			hogs.Unlock()
			if n > 0 {
				m.out.Store(90)
				m.short.Store(true)
				return
			}
			select {
			case <-done:
				return
			case <-time.After(5 * time.Millisecond):
			}
		}
	}()
	do()
	close(done)
}

func TestTheProgramThatFillsTheMemoryIsEnded(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("programs in groups of their own")
	}
	m := newMadeUpMemory(t)
	start := func(holds int) (*hog, chan struct{}) {
		cmd := exec.Command("sleep", "60")
		newProcessGroup(cmd)
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		m.holds.Store(cmd.Process.Pid, holds)
		h, over := watchMemory(cmd), make(chan struct{})
		go func() { _ = cmd.Wait(); close(over) }()
		t.Cleanup(func() { killGroup(cmd); <-over; h.stop() })
		return h, over
	}
	goesOn := func(when string, overs ...chan struct{}) {
		t.Helper()
		time.Sleep(60 * time.Millisecond)
		for i, o := range overs {
			select {
			case <-o:
				t.Errorf("%s: number %d was ended", when, i+1)
			default:
			}
		}
	}
	small, smallOver := start(20)
	big, bigOver := start(60)
	m.out.Store(80)
	goesOn("much is written out, and the system says it's fine", smallOver, bigOver)
	m.out.Store(40)
	m.short.Store(true)
	goesOn("less than half is written out", smallOver, bigOver)
	m.out.Store(80)
	select {
	case <-bigOver:
	case <-time.After(5 * time.Second):
		t.Fatal("the one that filled the memory goes on")
	}
	goesOn("the big one was ended, and the other isn't what did it", smallOver)
	late, lateOver := start(60)
	goesOn("it was so before this one began", smallOver, lateOver)
	if !big.stop() || small.stop() || late.stop() {
		t.Error("it isn't said which was ended")
	}
	m.out.Store(99)
	goesOn("nobody watches them any more", smallOver, lateOver)
	var none *hog
	if none.stop() || watchMemory(exec.Command("sleep")) != nil {
		t.Error("a program that never started was ended")
	}
}

func TestWhatsSaidOfAProgramThatFilledTheMemory(t *testing.T) {
	if runtime.GOOS != "darwin" || !checkSandboxOK() || findPython() == "" {
		t.Skip("needs macOS's sandbox and Python")
	}
	m := newMadeUpMemory(t)
	began := time.Now()
	b := newDeskBench(t)
	var res, shown string
	var bad bool
	m.fillsUp(func() { res, shown, bad, _ = b.runIt("sleep 60") })
	if !bad || !strings.HasPrefix(res, "It took more memory than this computer has, so it was stopped after ") || shown != "Ran `sleep 60`: it took too much memory, so it was stopped" {
		t.Errorf("a command: %s | %s", res, shown)
	}
	b.put("Documents/Chimera/My chat/sleeps.py", "import time\ntime.sleep(60)\n")
	b.a.tools.mu.Lock()
	b.a.tools.ext["python"] = ToolInfo{ID: "python", Have: true, Path: findPython(), Version: "Python 3.13"}
	b.a.tools.mu.Unlock()
	m.fillsUp(func() { res, shown, bad, _ = b.call("run_script", `{"path":"sleeps.py"}`) })
	if !bad || !strings.Contains(res, "It took more memory than this computer has, so it was stopped: have it work on less at a time") || !strings.Contains(shown, "stopped: it took too much memory") {
		t.Errorf("a script: %s | %s", res, shown)
	}

	a := checkApp(t, Config{CheckResults: true})
	a.tools.ext["python"] = ToolInfo{ID: "python", Have: true, Path: findPython(), Version: "Python 3.13"}
	var ran runResult
	m.fillsUp(func() { ran = a.checkScript(context.Background(), "run_python", "", "import time\ntime.sleep(60)\n") })
	if c := judgeRun("run_python", "Python", "", "", ran); !ran.TooBig || ran.OK || c.Outcome != "unsure" || !strings.Contains(c.Summary, "it took more memory than this computer has, so it was stopped") {
		t.Errorf("a script that's checked: %+v, %+v", ran, c)
	}

	d := NewApp(t.TempDir(), 0, 0, "")
	d.updateConfig(func(c *Config) { c.DeviceName = "FX4" })
	standInHead(t, d.dataDir, "slow", `{"chimera_plugin":1,"id":"slow","name":"Slow","version":"1","summary":"x","task_kinds":["image-generation"],"produces":["text/plain"],"entry":"run.py","interpreter":"python3"}`, "p.txt", []byte("made"))
	run := "import json, sys, time\nif '--probe' in sys.argv:\n    print(json.dumps({'have': True, 'caps': [], 'missing': []})); sys.exit(0)\ntime.sleep(60)\n"
	if err := os.WriteFile(filepath.Join(d.dataDir, "plugins", "slow", "run.py"), []byte(run), 0o644); err != nil {
		t.Fatal(err)
	}
	d.tools.scan()
	var head pluginRunResult
	m.fillsUp(func() {
		head = d.runPlugin(context.Background(), "s1", "slow", []byte(`{"request":"x","options":{}}`), nil)
	})
	if head.OK || !head.Retryable || head.Error != "The slow plugin took more memory than FX4 has, so Chimera stopped it." {
		t.Errorf("a Head: %+v", head)
	}

	p := newPaintBench(t, paintCard)
	m.fillsUp(func() {
		res, _, bad = toolCall(t, p.ts, "paint_box", `{"action": "tint", "picture": "beach.png", "colour": "slow"}`)
	})
	if !bad || !strings.Contains(res, "it took more memory than this computer has, so Chimera stopped it") {
		t.Errorf("another app: %s", res)
	}
	fakePrograms(t, map[string]string{"afconvert": "SECONDS=0; while [ $SECONDS -lt 30 ]; do :; done; exit 1\n"})
	b.put(chatHome+"/song.wav", string(testWave(8000, 1, 8000, 0)))
	m.fillsUp(func() { res, _, bad, _ = b.convert(`{"path": "song.wav", "save_as": "song.m4a"}`) })
	if !bad || !strings.Contains(res, "it took more memory than this computer has, so it was stopped") {
		t.Errorf("a program that makes one file of another: %s", res)
	}
	if d := time.Since(began); d > 50*time.Second {
		t.Errorf("they went on for %v", d)
	}
}

// Blender may take far more for a picture of a scene than it took to build it: what a render cuts up finer.
func TestABlenderThatFillsTheMemoryIsEnded(t *testing.T) {
	if runtime.GOOS != "darwin" || !checkSandboxOK() {
		t.Skip("needs macOS's sandbox")
	}
	m := newMadeUpMemory(t)
	ctx, dir := context.Background(), t.TempDir()
	slow := filepath.Join(dir, "blender")
	for p, words := range map[string]string{slow: "#!/usr/bin/perl\nsleep 60;\n", filepath.Join(dir, lookBlend): "a scene"} {
		if err := os.WriteFile(p, []byte(words), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	a := checkApp(t, Config{})
	a.tools.ext["blender"] = ToolInfo{ID: "blender", Have: true, Path: slow, Version: "Blender 5.2.2"}
	for name, do := range map[string]func() error{
		"a turntable": func() error {
			_, err := turnRun(ctx, slow, "", dir, nil, map[string]any{}, time.Minute, func(string, string) {})
			return err
		},
		"a game's model": func() error {
			_, _, err := finishProp(ctx, slow, nil, nil, finishJob{}, func(string) {})
			return err
		},
		"a visual memory's pictures": func() error { _, err := vmcBlenderRun(ctx, slow, resolved(t.TempDir()), nil, time.Minute); return err },
		"a long task's scene":        func() error { return a.hydraVMCScene(ctx, "import bpy\n", filepath.Join(dir, "scene.blend")) },
		"a look": func() error {
			if renderLook(ctx, slow, dir) != nil {
				t.Error("a look came back with a picture")
			}
			return errTooBig
		},
	} {
		began := time.Now()
		var err error
		if m.fillsUp(func() { err = do() }); err != errTooBig || time.Since(began) > 15*time.Second {
			t.Errorf("%s: %v after %v", name, err, time.Since(began))
		}
	}
}

// A Head that works through ComfyUI does little itself: it's ComfyUI that takes the memory, and that's ended.
func TestAComfyUIThatFillsTheMemoryIsEnded(t *testing.T) {
	r := comfyApp(t, nil)
	r.comfyHead(t, "models")
	r.mustAsk(t, "models", `{"seconds": 0}`)
	pids, _ := r.started(t)
	m := newMadeUpMemory(t)
	groupHolds = func(group int) int64 {
		if len(pids) == 1 && strconv.Itoa(group) == pids[0] {
			return 90
		}
		return 10
	}
	var res pluginRunResult
	m.fillsUp(func() { res = r.ask(context.Background(), "models", `{"seconds": 40}`, nil) })
	if res.OK || !res.Retryable || res.Seconds > 20 || !strings.HasPrefix(res.Error, "The models plugin took more memory than ") {
		t.Errorf("the Head said %+v", res)
	}
	pidGone(t, pids[0], 5*time.Second)
	m.out.Store(0)
	r.mustAsk(t, "models", `{"seconds": 0}`) // and it's started again for the next
}

// What the graphics chip's programs may take has a limit, whatever the program itself sets for when there's none.
func TestPyTorchCantTakeMoreThanTheMacHas(t *testing.T) {
	for name, env := range map[string][]string{"a Head": pluginEnv(PluginManifest{}, "", "", "", ""), "ComfyUI": comfyEnv(t.TempDir(), false)} {
		for _, l := range torchLimits {
			if !slices.Contains(env, l) {
				t.Errorf("%s runs without %s", name, l)
			}
		}
	}
}

func TestThisMacsMemoryIsRead(t *testing.T) {
	now, ok := systemMemory()
	if runtime.GOOS != "darwin" {
		if ok || watchMemory(&exec.Cmd{}) != nil {
			t.Error("there's nothing to watch here")
		}
		return
	}
	if ram := int64(detectSysInfo().RAMGB) << 30; !ok || now.all < ram-1<<30 || now.all > ram+2<<30 || now.out < 0 || now.out > 1<<40 {
		t.Fatalf("%+v %v, and it has %d", now, ok, ram)
	}
	cmd := exec.Command("/usr/bin/perl", "-e", `if (!fork) { my $x = "a" x 60_000_000; sleep 60; exit } sleep 60`)
	newProcessGroup(cmd)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { killGroup(cmd); _ = cmd.Wait() }()
	var n int64
	for until := time.Now().Add(10 * time.Second); n < 60e6 && time.Now().Before(until); time.Sleep(20 * time.Millisecond) {
		n = programsHold(cmd.Process.Pid) // what it started holds it
	}
	if n < 60e6 || n > 500e6 {
		t.Errorf("it holds 60 MB or a bit more, not %d", n)
	}

	// What it started may be in a group of its own, as InferSSD's server is.
	launcher := exec.Command("/usr/bin/perl", "-e", `my $n = 60_000_000; if (!fork) { setpgrp; my $x = "a" x $n; sleep 1 while getppid > 1; exit } sleep 60`)
	newProcessGroup(launcher)
	if err := launcher.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { killGroup(launcher); _ = launcher.Wait() }()
	for until := time.Now().Add(10 * time.Second); engineHolds(launcher.Process.Pid) < 60e6 && time.Now().Before(until); time.Sleep(20 * time.Millisecond) {
	}
	if all, group := engineHolds(launcher.Process.Pid), programsHold(launcher.Process.Pid); all < 60e6 || all > 500e6 || group > 30e6 || engineHolds(0) != 0 {
		t.Errorf("it and what it started hold %d, its group %d, and nothing %d", all, group, engineHolds(0))
	}
}

// runWatched alone looks at a program's memory. Whoever calls it has put the program under a watchdog itself; for the
// rest there's runGuarded. A diagram's program and the file converter's had none until 1.4.1.
func TestNoProgramIsRunThatCouldOutliveChimera(t *testing.T) {
	files, _ := filepath.Glob("*.go")
	n := 0
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") || f == "runaway.go" {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, part := range strings.Split(string(b), "\nfunc ") {
			if !strings.Contains(part, "runWatched(") {
				continue
			}
			n++
			if name, _, _ := strings.Cut(part, "{"); !strings.Contains(part, "watchedCommand(") {
				t.Errorf("%s: func %sruns a program that goes on when Chimera is killed", f, name)
			}
		}
	}
	if n < 5 {
		t.Fatalf("only %d places were found that run one", n)
	}
}
