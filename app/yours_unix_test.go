//go:build !windows

package main

import (
	"fmt"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

// aCounter is a program that counts in a file as long as it isn't stopped, and its number.
func aCounter(t *testing.T) (pid int, count func() int) {
	t.Helper()
	file := filepath.Join(t.TempDir(), "count")
	cmd := exec.Command("/bin/sh", "-c", `i=0; while :; do i=$((i+1)); echo $i > "$0"; sleep 0.02; done`, file)
	newProcessGroup(cmd)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { killGroup(cmd); _ = cmd.Wait() })
	return cmd.Process.Pid, func() int { b, _ := os.ReadFile(file); n, _ := strconv.Atoi(strings.TrimSpace(string(b))); return n }
}

// counts says whether the program counts on within a moment.
func counts(count func() int, within time.Duration) bool {
	from := count()
	for end := time.Now().Add(within); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if count() > from+1 {
			return true
		}
	}
	return false
}

// A program stands still and goes on where it was; and when Chimera ends meanwhile, something else has it go on.
func TestAProgramStandsStillAndGoesOn(t *testing.T) {
	pid, count := aCounter(t)
	if !counts(count, 5*time.Second) {
		t.Fatal("it doesn't count at all")
	}
	still := standStill([]int{-pid, 1, 0, -1})
	time.Sleep(60 * time.Millisecond) // what it had begun
	if !slices.Equal(still, []int{-pid}) || counts(count, 400*time.Millisecond) {
		t.Fatalf("it goes on counting (%v)", still)
	}
	at := count()
	goOn(still)
	if !counts(count, 5*time.Second) || count() <= at {
		t.Fatal("it doesn't go on")
	}
	// Chimera ends: its end of the guard's line breaks.
	g := guardStill([]int{-pid})
	if g == nil || !g.covers([]int{-pid}) || g.covers([]int{pid}) || (*stillGuard)(nil).covers(nil) {
		t.Fatal("no guard")
	}
	standStill([]int{-pid})
	time.Sleep(60 * time.Millisecond)
	if counts(count, 300*time.Millisecond) {
		t.Fatal("it goes on counting beside its guard")
	}
	g.line.Close()
	if !counts(count, 5*time.Second) {
		t.Fatal("nobody had it go on")
	}
	_ = g.sh.Wait()
	// Called off, the guard does nothing more: the number may be another program's by then.
	g = guardStill([]int{-pid})
	standStill([]int{-pid})
	g.stop()
	if time.Sleep(60 * time.Millisecond); counts(count, 300*time.Millisecond) {
		t.Error("a guard that was called off had it go on")
	}
	goOn([]int{-pid})
	(*stillGuard)(nil).stop()
	if err := syscall.Kill(pid, 0); err != nil {
		t.Error(err)
	}
}

// While a step runs, its model stands still when it should, whoever asked hears why, and nothing of it is left at the end.
func TestTheNetworksWorkGivesWayHere(t *testing.T) {
	pid, count := aCounter(t)
	load := filepath.Join(t.TempDir(), "sys.json")
	theirs := func(others, all int) {
		t.Helper()
		if err := os.WriteFile(load, []byte(fmt.Sprintf(`{"load":{"gpu":%d,"cpu":5,"mem":40,"others":%d}}`, all, others)), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	theirs(0, 0)
	t.Setenv("CHIMERA_SYSINFO", load)
	a := NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:1")
	a.engines.mu.Lock()
	cmd := &exec.Cmd{Process: &os.Process{Pid: pid}}
	a.engines.engines["writer"] = &engine{spec: EngineSpec{ID: "writer", Name: "Writer"}, status: "ready", cmd: cmd}
	a.engines.mu.Unlock()
	rs := &runningStep{ID: "s1", engine: "writer"}
	a.node.mu.Lock()
	a.node.running["s1"] = rs
	a.node.mu.Unlock()
	out := &relay{}
	stood := a.yours.begin(rs, out.waits)
	said := func() string {
		out.mu.Lock()
		defer out.mu.Unlock()
		return fmt.Sprintf("%s %v", out.status, out.still)
	}
	until := func(what string, ok func() bool) {
		t.Helper()
		for end := time.Now().Add(15 * time.Second); !ok(); time.Sleep(20 * time.Millisecond) {
			if time.Now().After(end) {
				t.Fatalf("not %s: %q, waits %q", what, said(), a.yours.waits())
			}
		}
	}
	if a.yours.waits() != "" || !counts(count, 5*time.Second) {
		t.Fatal("it waits for nobody")
	}
	theirs(30, 90)
	name := a.config().DeviceName
	until("waiting", func() bool { return said() == "Waits: other programs on "+name+" need its graphics chip true" })
	until("standing still", func() bool { return !counts(count, 200*time.Millisecond) })
	if !strings.HasPrefix(a.yours.waits(), "Your own programs are using this computer's graphics chip.") || a.yours.stoodStill() <= 0 {
		t.Errorf("new work may begin: %q", a.yours.waits())
	}
	theirs(3, 4)
	until("going on", func() bool { return said() == "Goes on false" && counts(count, time.Second) })
	if a.yours.waits() != "" {
		t.Errorf("nothing new begins, though they're done: %q", a.yours.waits())
	}
	// The step ends while they're at it: its model goes on, and nothing new begins until they're done.
	theirs(30, 90)
	until("waiting again", func() bool { return a.yours.waits() != "" })
	a.node.mu.Lock()
	delete(a.node.running, "s1")
	a.node.ranAt = time.Now()
	a.node.mu.Unlock()
	if took := stood(); took < time.Second || took > 20*time.Second {
		t.Errorf("it stood still for %v", took)
	}
	if !counts(count, 5*time.Second) {
		t.Error("its program was left standing still")
	}
	if a.yours.waits() == "" {
		t.Error("something new begins at once, in the middle of their work")
	}
	a.yours.heard(&Load{GPU: 90, Others: 60})
	if a.yours.waits() == "" {
		t.Error("they're still at it")
	}
	a.yours.heard(&Load{GPU: 10, Others: 10})
	if a.yours.waits() != "" {
		t.Error("they're done, and nothing new begins")
	}
}

// From end to end: a reply that another computer writes stands still while that computer's person needs it, its asker reads why,
// and it goes on without a word lost. A new step for that computer waits meanwhile, and goes there once it's free.
func TestAReplyWaitsForAnotherComputersPerson(t *testing.T) {
	load := filepath.Join(t.TempDir(), "sys.json")
	theirs := func(n int) {
		t.Helper()
		if err := os.WriteFile(load+".new", []byte(fmt.Sprintf(`{"load":{"gpu":%d,"cpu":5,"mem":40,"others":%d}}`, n, n)), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(load+".new", load); err != nil {
			t.Fatal(err)
		}
	}
	theirs(0)
	t.Setenv("CHIMERA_SYSINFO", load)
	hub := helperTestHub(t)
	hubSrv := httptest.NewServer(hub.routes())
	defer hubSrv.Close()
	me := NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:1")
	me.updateConfig(func(c *Config) { c.HubAddress, c.Token, c.DeviceName, c.Owner = hubSrv.URL, "tok-a", "Studio", "Sam" })
	lendApp, _, _ := lendingApp(t, func(s *EngineSpec) { s.Lend, s.ParamsB = true, 125 })
	lendApp.updateConfig(func(c *Config) { c.HubAddress, c.Token, c.DeviceName, c.Owner = hubSrv.URL, "tok-w", "FX4", "Ana" })
	hub.mu.Lock()
	hub.st.Devices["a"] = &hubDevice{ID: "a", Name: "Studio", Owner: "Sam", Token: "tok-a", online: true, lastSeen: time.Now()}
	hub.st.Devices["w"] = &hubDevice{ID: "w", Name: "FX4", Owner: "Ana", Token: "tok-w", lastSeen: time.Now()}
	hub.tokens["tok-a"], hub.tokens["tok-w"] = "a", "w"
	hub.mu.Unlock()
	go lendApp.node.membershipLoop()
	go lendApp.loadLoop()
	t.Cleanup(func() { lendApp.quitOnce.Do(func() { close(lendApp.quit) }) })
	if err := lendApp.node.Connect(); err != nil {
		t.Fatal(err)
	}
	defer lendApp.node.Disconnect("now")
	device := func(ok func(d *hubDevice) bool) bool {
		hub.mu.Lock()
		defer hub.mu.Unlock()
		return ok(hub.st.Devices["w"])
	}
	until := func(what string, ok func() bool) {
		t.Helper()
		for end := time.Now().Add(20 * time.Second); !ok(); time.Sleep(20 * time.Millisecond) {
			if time.Now().After(end) {
				t.Fatalf("not %s", what)
			}
		}
	}
	until("offering its engine", func() bool {
		return device(func(d *hubDevice) bool { return d.lending && hasModel(d.models, "fake") })
	})
	ask := func(words string) (gen *generation, told func() string, length func() int) {
		t.Helper()
		gen, err := me.gens.Start(chatReq{Message: words, Model: "fake", Target: "w", Thinking: "off"})
		if err != nil {
			t.Fatal(err)
		}
		_, ch := gen.Subscribe()
		var mu sync.Mutex
		var said []string
		n := 0
		go func() {
			for ev := range ch {
				mu.Lock()
				if ev.Type == "status" {
					said = append(said, ev.Reason)
				}
				n += len(ev.Content)
				mu.Unlock()
			}
		}()
		return gen, func() string { mu.Lock(); defer mu.Unlock(); return strings.Join(said, " | ") }, func() int { mu.Lock(); defer mu.Unlock(); return n }
	}
	gen, told, length := ask("slow please")
	until("writing", func() bool { return length() > 20 })
	theirs(90)
	until("waiting", func() bool { return strings.Contains(told(), "Waits: other programs on FX4 need its graphics chip") })
	time.Sleep(400 * time.Millisecond) // what was on its way
	at := length()
	time.Sleep(1200 * time.Millisecond)
	if n := length(); n != at || at > 1000 {
		t.Errorf("it writes on: %d, then %d", at, n)
	}
	until("told of it", func() bool {
		return device(func(d *hubDevice) bool { return d.givesWay && !d.lending && d.lendsSoon })
	})
	second, _, _ := ask("hello there") // for that computer alone: it waits, and isn't refused
	time.Sleep(1200 * time.Millisecond)
	if n := length(); n != at || !device(func(d *hubDevice) bool { return hub.activeLocked(d.ID) == 1 }) {
		t.Errorf("a new step begins there: %d", n)
	}
	theirs(0)
	waitSaved(t, me, gen)
	waitSaved(t, me, second)
	for g, want := range map[*generation]string{gen: strings.Repeat("w ", 600) + "Hello there.", second: "Hello there."} {
		s, _ := me.sessions.Get(g.sessionID)
		if m := s.Messages[len(s.Messages)-1]; m.Status != "" || m.Error != "" || m.Content != want || m.Device != "FX4" {
			t.Errorf("the reply has %d letters, want %d: %q %q on %s", len(m.Content), len(want), m.Status, m.Error, m.Device)
		}
	}
	if s := told(); !strings.HasSuffix(s, "Goes on") {
		t.Errorf("its asker reads %q", s)
	}
	lendApp.perf.mu.Lock()
	runs := lendApp.perf.m[normModel("engine:fake")].Runs
	lendApp.perf.mu.Unlock()
	if runs != 1 { // the second reply's alone: the first was slower than its model is
		t.Errorf("speeds were noted from %d replies, want 1", runs)
	}
}
