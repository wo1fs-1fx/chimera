//go:build !windows

package main

import (
	"bufio"
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
)

// What Chimera starts ends with it, with what that started, and its folder goes; what it ends itself
// is left to it.
func TestAWatchdogEndsWhatChimeraStarted(t *testing.T) {
	start := func() (cmd *exec.Cmd, folder string, over chan struct{}) {
		folder = filepath.Join(t.TempDir(), "it's its own; $(touch x)")
		if err := os.MkdirAll(filepath.Join(folder, "sub"), 0o700); err != nil {
			t.Fatal(err)
		}
		cmd = exec.Command("/bin/sh", "-c", "sleep 60 | sleep 60")
		newProcessGroup(cmd)
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		over = make(chan struct{})
		go func() { _ = cmd.Wait(); close(over) }()
		// Both of them run: one the shell is just starting may miss the Ctrl-C, and is only killed 10 s later.
		up := regexp.MustCompile(`(?m)^\s*\d+\s+\d+\s+` + strconv.Itoa(cmd.Process.Pid) + `\s+sleep 60\s*$`)
		waitFor(t, "its two programs", func() bool { return len(up.FindAllString(programTable(), -1)) == 2 })
		return cmd, folder, over
	}
	cmd, folder, over := start()
	w := startWatchdog(cmd, folder)
	if w == nil {
		t.Fatal("no watchdog")
	}
	w.pipe.Close() // as when Chimera is killed
	select {
	case <-over:
	case <-time.After(20 * time.Second):
		t.Fatal("the program outlived Chimera")
	}
	waitFor(t, "its folder to go", func() bool { return !fileExists(folder) })
	waitFor(t, "what it started to end", func() bool { return groupGone(cmd.Process.Pid) })

	cmd, folder, over = start()
	w = startWatchdog(cmd, folder)
	w.stop()
	w.stop()
	(*childWatch)(nil).stop()
	time.Sleep(300 * time.Millisecond)
	select {
	case <-over:
		t.Error("a watchdog that was called off ended its program")
	default:
	}
	if !fileExists(folder) {
		t.Error("and removed its folder")
	}
	killGroup(cmd)
	<-over
}

// The real thing: a Chimera is killed while it draws a diagram and while it converts a file, and the program goes too.
func TestDiagramsAndConversionsEndWithChimera(t *testing.T) {
	const env = "CHIMERA_TEST_STUCK"
	if what, exe, ok := strings.Cut(os.Getenv(env), "|"); ok { // the Chimera that is killed
		if what == "a diagram" {
			_, err := runD2(context.Background(), exe, "a -> b")
			t.Fatal("it came to an end: ", err)
		}
		convertProgram = func(string) string { return exe }
		c := &converting{ctx: context.Background(), dir: filepath.Dir(exe)}
		_, err := c.program(time.Minute, nil, "ffmpeg")
		t.Fatal("it came to an end: ", err)
	}
	for _, what := range []string{"a diagram", "a conversion"} {
		t.Run(what, func(t *testing.T) {
			exe := stuckProgram(t, "")
			me := exec.Command(os.Args[0], "-test.run=^TestDiagramsAndConversionsEndWithChimera$")
			me.Env = append(os.Environ(), env+"="+what+"|"+exe)
			var said bytes.Buffer
			me.Stdout, me.Stderr = &said, &said
			if err := me.Start(); err != nil {
				t.Fatal(err)
			}
			ended := make(chan struct{})
			go func() { _ = me.Wait(); close(ended) }()
			defer func() { _ = me.Process.Kill(); <-ended }()
			waitWithin(t, "the program to run", time.Minute, func() bool {
				select {
				case <-ended:
					t.Fatalf("it didn't run: %s", said.String())
				default:
				}
				return len(runningAs(exe)) > 0
			})
			time.Sleep(500 * time.Millisecond) // it has only just begun
			if len(runningAs(exe)) == 0 {
				t.Fatal("the program ended before Chimera did")
			}
			_ = me.Process.Kill()
			<-ended
			waitWithin(t, "the program to end", 20*time.Second, func() bool { return len(runningAs(exe)) == 0 })
		})
	}
}

// A D2 that hangs, and doesn't listen when it's told to stop, is ended all the same.
func TestADrawingThatHangsIsEnded(t *testing.T) {
	exe := stuckProgram(t, "trap '' TERM")
	most, end := diagramTime, diagramEnd
	diagramTime, diagramEnd = 700*time.Millisecond, 200*time.Millisecond
	t.Cleanup(func() { diagramTime, diagramEnd = most, end })
	over := make(chan error, 1)
	go func() { _, err := runD2(context.Background(), exe, "a -> b"); over <- err }()
	select {
	case err := <-over:
		if err == nil || !strings.Contains(err.Error(), "too long") {
			t.Errorf("it's said to have ended with %v", err)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("the drawing never comes to an end")
	}
	waitWithin(t, "the program to end", 5*time.Second, func() bool { return len(runningAs(exe)) == 0 })
}

// whileItsTest begins the endless loop of a program that a test starts by itself, without Chimera's watchdog: it goes on as long
// as the test program runs. A test can be cut off (a time limit, a memory guard) before it has cleaned up: a counter counted on for
// seven hours after its test, 50 programs a second (Dec 27 2026).
const whileItsTest = `while kill -0 $PPID 2>/dev/null; do`

func TestAStandInEndsWithItsTest(t *testing.T) {
	// A shell plays the test program: it starts the counter and is gone at once.
	out, err := exec.Command("/bin/sh", "-c", `/bin/sh -c "$1" "$2" >/dev/null 2>&1 & echo $!`, "x", counting, filepath.Join(t.TempDir(), "count")).Output()
	pid := atoiDefault(strings.TrimSpace(string(out)), 0)
	if err != nil || pid < 2 {
		t.Fatalf("no counter: %q %v", out, err)
	}
	t.Cleanup(func() { _ = killProgram(pid) })
	waitWithin(t, "the counter to end", 5*time.Second, func() bool { return !programRuns(pid) })
}

// stuckProgram is one that never comes to an end by itself, and is gone after the test; first is what it does before.
func stuckProgram(t *testing.T, first string) string {
	t.Helper()
	exe := filepath.Join(t.TempDir(), "stuck")
	if err := os.WriteFile(exe, []byte("#!/bin/bash\n"+first+"\nwhile :; do :; done\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		for _, pid := range runningAs(exe) {
			_ = killProgram(pid)
		}
	})
	return exe
}

// runningAs is every program with this file in its command line.
func runningAs(file string) (pids []int) {
	for _, l := range strings.Split(programTable(), "\n") {
		if f := strings.Fields(l); len(f) > 3 && strings.Contains(l, file) {
			pids = append(pids, atoiDefault(f[0], 0))
		}
	}
	return pids
}

// shells are the ones sh may be: bash on a Mac, dash on Ubuntu.
func shells() (out []string) {
	for _, sh := range []string{"/bin/sh", "/bin/dash", "/bin/bash"} {
		if fileExists(sh) {
			out = append(out, sh)
		}
	}
	return out
}

// A program that has something to save before it ends gets the time for it, whatever shell the watchdog is.
func TestAWatchdogLetsAProgramFinish(t *testing.T) {
	for _, sh := range shells() {
		saved := filepath.Join(t.TempDir(), "saved")
		cmd := exec.Command("/bin/sh", "-c", `trap 'sleep 1; echo x > "$1"; exit 0' INT; echo ready; `+whileItsTest+` sleep 0.1; done`, "x", saved)
		newProcessGroup(cmd)
		says, err := cmd.StdoutPipe()
		if err != nil {
			t.Fatal(err)
		}
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		_, _ = bufio.NewReader(says).ReadString('\n')
		w := exec.Command(sh, "-c", watchScript, "chimera-watch", strconv.Itoa(cmd.Process.Pid), "") // its input is at its end: Chimera is gone
		newProcessGroup(w)
		if out, err := w.CombinedOutput(); err != nil && len(out) > 0 {
			t.Errorf("%s: %v: %s", sh, err, out)
		}
		if _ = cmd.Wait(); !fileExists(saved) || !groupGone(cmd.Process.Pid) {
			t.Errorf("with %s it was killed before it had saved", sh)
		}
	}
}

// The programs that run are listed on Linux too, whose ps refuses options a Mac's takes.
func TestTheRunningProgramsAreListedOnLinuxToo(t *testing.T) {
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "ps"), []byte("#!/bin/sh\ncase \"$1\" in -*A*x*|-*x*A*) echo 'error: unsupported option (BSD syntax)' >&2; exit 1 ;; esac\nexec /bin/ps \"$@\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	me := strconv.Itoa(os.Getpid())
	for what, got := range map[string]string{"with their groups": programTable(), "their command lines": runningCommands(), "for InferSSD": programLines()} {
		if !strings.Contains(got, filepath.Base(os.Args[0])) || what != "their command lines" && !regexp.MustCompile(`(?m)^\s*`+me+`\s`).MatchString(got) {
			t.Errorf("%s: this one isn't among %d", what, strings.Count(got, "\n"))
		}
	}
}

// Linux counts the threads of a person's programs, not the programs, and dash has a name of its own for the limit.
func TestACommandsProgramsAreHeldToALimitOnLinux(t *testing.T) {
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "ps"), []byte("#!/bin/sh\n[ \"$1 $2 $4 $5\" = '-L -U -o lwp=' ] || exit 1\ni=0; while [ $i -lt 700 ]; do echo \"  $i\"; i=$((i+1)); done\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	shellOf(t, "linux")
	argv := fewer([]string{"/bin/bash", "-c", "ulimit -u"})
	if len(argv) < 6 || argv[0] != "/bin/sh" {
		t.Fatalf("no limit: %q", argv)
	}
	want := strconv.Itoa(700 + 3*swarm)
	for _, sh := range shells() {
		if out, err := exec.Command(sh, argv[1:]...).CombinedOutput(); err != nil || strings.TrimSpace(string(out)) != want {
			t.Errorf("with %s: %s, %v; it should be %s", sh, out, err, want)
		}
	}
}
