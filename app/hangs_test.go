//go:build !windows

package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// TestFakeChimeraThatHangs is no test: it's a Chimera that never comes to its end after it was asked to quit, with
// an engine and its own Ollama running, for TestAChimeraThatHangsEndsWithItsPrograms.
func TestFakeChimeraThatHangs(t *testing.T) {
	dir, exe := os.Getenv("CHIMERA_FAKE_HANGS_IN"), os.Getenv("CHIMERA_FAKE_OWN_EXE")
	if dir == "" {
		t.Skip("the Chimera that hangs, for another test")
	}
	a := NewApp(dir, 0, 0, "")
	a.sys = SysInfo{OS: "Linux"}
	b := a.ollama.builtin
	b.pins = ollamaPins{Version: "99.0.1"}
	b.installed = func() (ollamaRuntime, bool) {
		return ollamaRuntime{Version: "99.0.2", Dir: filepath.Dir(exe), Exe: exe}, true
	}
	b.system = "linux-amd64" // where an installed one is run
	if err := a.ollama.wake(context.Background()); err != nil {
		fmt.Println("wake:", err)
		os.Exit(3)
	}
	if err := a.engines.StartByHand(context.Background(), "fake"); err != nil {
		fmt.Println("engine:", err)
		os.Exit(3)
	}
	a.engines.mu.Lock()
	pid := a.engines.engines["fake"].cmd.Process.Pid
	a.engines.mu.Unlock()
	fmt.Println("UP", pid)
	a.tasks.mu.Lock() // the first thing quitting does never comes to an end
	defer endAfter(500 * time.Millisecond)()
	a.Shutdown()
	fmt.Println("it came to its end")
}

// A Chimera that hangs while it quits ends all the same, says in its log what it was doing, and its engine and its
// Ollama end with it, though it never got to stopping them.
func TestAChimeraThatHangsEndsWithItsPrograms(t *testing.T) {
	o := newOwnOllamaApp(t)
	script := filepath.Join(t.TempDir(), "ollama")
	if err := os.WriteFile(script, []byte(fakeOllamaScript(t)), 0o755); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	spec, _ := json.Marshal([]EngineSpec{{ID: "fake", Name: "Fake Flash", Port: freePort(t), Context: 32768, MaxTokens: 8192, StartSeconds: 30,
		Command: []string{os.Args[0], "-test.run=^TestFakeEngineServer$", "--", "fake-engine", "{port}", filepath.Join(dir, "requests.jsonl")}}})
	if err := os.WriteFile(filepath.Join(dir, "engines.json"), spec, 0o644); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestFakeChimeraThatHangs$")
	cmd.Env = append(os.Environ(), "CHIMERA_FAKE_HANGS_IN="+dir, "CHIMERA_FAKE_OWN_EXE="+script, "TMPDIR="+t.TempDir())
	var said bytes.Buffer
	cmd.Stderr = &said
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cmd.Process.Kill() }()
	engine, rest := 0, []string{}
	for r := bufio.NewScanner(out); r.Scan(); {
		if pid, ok := strings.CutPrefix(r.Text(), "UP "); ok {
			engine, _ = strconv.Atoi(pid)
			server, child := o.lastPID(t)
			for _, pid := range []int{engine, server, child} {
				if pid <= 0 || !programRuns(pid) {
					t.Errorf("program %d isn't up", pid)
				}
			}
			continue
		}
		rest = append(rest, r.Text())
	}
	err = cmd.Wait()
	if engine == 0 || cmd.ProcessState.ExitCode() != 1 {
		t.Fatalf("it ended with %v, saying %q\n%s", err, rest, said.String())
	}
	for _, words := range []string{"Stopping took longer than 500ms", "(*TaskManager).CancelAll", "(*App).Shutdown"} {
		if !strings.Contains(said.String(), words) {
			t.Errorf("its log doesn't have %q:\n%s", words, said.String())
		}
	}
	server, child := o.lastPID(t)
	for what, pid := range map[string]int{"its engine": engine, "its Ollama": server, "what that had started": child} {
		waitWithin(t, what+" to end", 20*time.Second, func() bool { return !programRuns(pid) })
	}
}

// The limit is more than its parts wait for on purpose, and less than anyone waits for it.
func TestTheLimitForStopping(t *testing.T) {
	parts := 3*shutdownKeepsWait + stopAllWait + 3*2*time.Second
	if stopLimit < parts+5*time.Second || stopLimit > takeOverWait-5*time.Second {
		t.Errorf("stopping has %s; its parts may take %s, and a newer copy waits %s", stopLimit, parts, takeOverWait)
	}
	b, err := os.ReadFile("window/mac/Sources/AppDelegate.swift")
	if err != nil {
		t.Fatal(err)
	}
	_, after, _ := strings.Cut(string(b), "static var patience: TimeInterval = ")
	first, _, _ := strings.Cut(after, "\n")
	if secs, err := strconv.Atoi(first); err != nil || time.Duration(secs)*time.Second < stopLimit+5*time.Second {
		t.Errorf("the window ends it after %q seconds, and it gives itself %s", first, stopLimit)
	}
	if done := endAfter(20 * time.Millisecond); done != nil {
		done() // called off: this test is still here
	}
	time.Sleep(60 * time.Millisecond)
}

// TestFakeChimeraProgram is no test: it's the whole program with a window's line, as its window starts it.
func TestFakeChimeraProgram(t *testing.T) {
	args := os.Getenv("CHIMERA_FAKE_PROGRAM")
	if args == "" {
		t.Skip("the program that other tests start")
	}
	placeSoon, takeOverWait = 150*time.Millisecond, 8*time.Second
	if os.Getenv("CHIMERA_FAKE_WAIT") != "" {
		takeOverWait = 600 * time.Millisecond
	}
	openApp = func(args ...string) error { fmt.Printf("OPEN %q\n", args); return nil }
	os.Args = append([]string{"chimera"}, strings.Split(args, "\n")...)
	main()
	os.Exit(0)
}

// behindAWindow starts it on a data folder and gives its line: what it says, and what it's told.
func behindAWindow(t *testing.T, dir string, env ...string) (cmd *exec.Cmd, tell io.WriteCloser, said chan shellSays) {
	t.Helper()
	port := freePorts(t, uiPortTries+1)
	cmd = exec.Command(os.Args[0], "-test.run=^TestFakeChimeraProgram$")
	cmd.Env = append(append(os.Environ(), "HOME="+t.TempDir(), "TMPDIR="+t.TempDir(), "CHIMERA_NO_AUTOPOOL=1", "CHIMERA_NO_BUILTIN_OLLAMA=1", "CHIMERA_FAKE_PROGRAM="+
		strings.Join([]string{"--shell", "mac", "--data-dir", dir, "--ui-port", strconv.Itoa(port), "--hub-port", strconv.Itoa(port + uiPortTries), "--ollama", "http://127.0.0.1:1"}, "\n")), env...)
	tell, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	said = make(chan shellSays, 20)
	go func() {
		defer close(said)
		for r := bufio.NewScanner(out); r.Scan(); {
			var m shellSays
			if rest, ok := strings.CutPrefix(r.Text(), "CHIMERA "); ok && json.Unmarshal([]byte(rest), &m) == nil {
				said <- m
			}
		}
	}()
	return cmd, tell, said
}

func nextSaid(t *testing.T, said chan shellSays) shellSays {
	t.Helper()
	select {
	case m, ok := <-said:
		if !ok {
			t.Fatal("it ended without another word")
		}
		return m
	case <-time.After(15 * time.Second):
		t.Fatal("it says nothing")
	}
	return shellSays{}
}

// A start that waits for another copy to go tells its window, and ends at once when that's closed, or gone.
func TestAStartThatWaitsCanBeCalledOff(t *testing.T) {
	for _, how := range []string{"quit", "lost"} {
		t.Run(how, func(t *testing.T) {
			dir := t.TempDir()
			unlock, ok := lockFolder(runLockPath(dir)) // the other copy: it holds the folder and doesn't answer
			if !ok {
				t.Fatal("the folder is taken")
			}
			defer unlock()
			cmd, tell, said := behindAWindow(t, dir)
			if m := nextSaid(t, said); m.Type != "waiting" {
				t.Fatalf("it says %+v", m)
			}
			start := time.Now()
			if how == "quit" {
				fmt.Fprintln(tell, "quit")
			} else {
				tell.Close()
			}
			var then []shellSays // one that's gone hears nothing any more
			for m := range said {
				then = append(then, m)
			}
			if how == "quit" && (len(then) != 1 || then[0].Type != "quitting" || then[0].Why != "asked") {
				t.Errorf("then %+v", then)
			}
			err := cmd.Wait()
			if took := time.Since(start); err != nil || took > 4*time.Second {
				t.Errorf("it ended after %s: %v", took, err)
			}
		})
	}
}

// One that doesn't have to wait doesn't say so, and closing its window later quits it as always.
func TestAStartThatNeedNotWait(t *testing.T) {
	cmd, tell, said := behindAWindow(t, t.TempDir())
	if m := nextSaid(t, said); m.Type != "ready" {
		t.Fatalf("it says %+v", m)
	}
	time.Sleep(300 * time.Millisecond)
	fmt.Fprintln(tell, "quit")
	var types []string
	for m := range said {
		types = append(types, m.Type)
	}
	if err := cmd.Wait(); err != nil || slices.Contains(types, "waiting") || !slices.Contains(types, "quitting") {
		t.Errorf("it ended with %v, saying %q", err, types)
	}
}

// Why it can't start comes as one word on its line, with the copy that's in the way when that may be ended.
func TestAChimeraThatCantStartSaysWhy(t *testing.T) {
	t.Run("another copy doesn't answer", func(t *testing.T) {
		dir := t.TempDir()
		unlock, ok := lockFolder(runLockPath(dir))
		if !ok {
			t.Fatal("the folder is taken")
		}
		defer unlock()
		writeRunFile(dir, runFile{PID: os.Getpid(), Port: 1, Version: Version, Ended: "asked"})
		cmd, _, said := behindAWindow(t, dir, "CHIMERA_FAKE_WAIT=short")
		m := nextSaid(t, said)
		for m.Type == "waiting" {
			m = nextSaid(t, said)
		}
		if m.Type != "stuck" || m.PID != os.Getpid() || m.Text != "Another copy of Chimera has this data folder open and isn't answering." {
			t.Errorf("it says %+v", m)
		}
		if cmd.Wait() == nil {
			t.Error("and ends as if all were well")
		}
	})
	t.Run("its folder can't be made", func(t *testing.T) {
		file := filepath.Join(t.TempDir(), "taken")
		if err := os.WriteFile(file, []byte("a file"), 0o644); err != nil {
			t.Fatal(err)
		}
		cmd, _, said := behindAWindow(t, file)
		if m := nextSaid(t, said); m.Type != "stuck" || m.PID != 0 || !strings.HasPrefix(m.Text, "Its data folder couldn't be made (") || !strings.Contains(m.Text, file) {
			t.Errorf("it says %+v", m)
		}
		if cmd.Wait() == nil {
			t.Error("and ends as if all were well")
		}
	})
}

// Only a Chimera that still runs may be offered for ending, never another program that got its number.
func TestWhoHoldsTheFolder(t *testing.T) {
	dir := t.TempDir()
	if pid := folderHolder(dir); pid != 0 {
		t.Errorf("nobody noted, and it's %d", pid)
	}
	bin := t.TempDir()
	run := func(name string) int {
		p := filepath.Join(bin, name)
		if err := os.Symlink("/bin/sleep", p); err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command(p, "60")
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
		return cmd.Process.Pid
	}
	ended := exec.Command("/bin/sleep", "0")
	if err := ended.Run(); err != nil {
		t.Fatal(err)
	}
	mine, other := run("chimera"), run("another")
	for _, c := range []struct {
		what      string
		pid, want int
	}{{"a Chimera", mine, mine}, {"another program", other, 0}, {"one that has ended", ended.ProcessState.Pid(), 0}, {"this one", os.Getpid(), 0}, {"no number", 0, 0}, {"no such number", -4, 0}} {
		writeRunFile(dir, runFile{PID: c.pid, Port: 1, Version: Version})
		if got := folderHolder(dir); got != c.want {
			t.Errorf("%s (%d): %d", c.what, c.pid, got)
		}
	}
}

// The Mac app that a program in it opens runs in another folder than the terminal it was started in.
func TestAFolderGivenInATerminalReachesTheMacApp(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("only a Mac has the app")
	}
	here := realDir(t.TempDir())
	in := filepath.Join(here, "Chimera.app", "Contents", "MacOS")
	if err := os.MkdirAll(in, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(in, macShellName), nil, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(os.Args[0], filepath.Join(in, "chimera")); err != nil {
		t.Skip(err) // the test itself is on another drive
	}
	cmd := exec.Command(filepath.Join(in, "chimera"), "-test.run=^TestFakeChimeraProgram$")
	cmd.Dir = here
	cmd.Env = append(os.Environ(), "HOME="+t.TempDir(), "TMPDIR="+t.TempDir(), "CHIMERA_NO_AUTOPOOL=1", "CHIMERA_FAKE_PROGRAM=--data-dir\n./mine\n--ui-port\n7999")
	out, err := cmd.Output()
	if want := fmt.Sprintf("OPEN %q\n", []string{"-n", filepath.Join(here, "Chimera.app"), "--args", "--data-dir", filepath.Join(here, "mine"), "--ui-port", "7999"}); err != nil || !strings.Contains(string(out), want) {
		t.Errorf("it opened %s(%v), want %s", out, err, want)
	}
}

func TestADataFolderOnTheWayToAnotherFolder(t *testing.T) {
	here, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for in, want := range map[string]string{
		"--data-dir ./mine --ui-port 7000": "--data-dir " + here + "/mine --ui-port 7000",
		"-data-dir=mine":                   "--data-dir=" + here + "/mine",
		"--data-dir /a/b":                  "--data-dir /a/b",
		"--ui-port 7000 --data-dir":        "--ui-port 7000 --data-dir",
		"--data-dir=":                      "--data-dir=",
		"data-dir mine":                    "data-dir mine",
	} {
		args := strings.Fields(in)
		if got := strings.Join(fullDataDir(args), " "); got != want {
			t.Errorf("%q: %q", in, got)
		}
		if strings.Join(args, " ") != in {
			t.Errorf("%q was changed where it stands", in)
		}
	}
}
