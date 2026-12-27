//go:build !windows

package main

import (
	"bufio"
	"fmt"
	"net/http"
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

// counting is a shell's script that counts in a file.
const counting = `i=0; ` + whileItsTest + ` i=$((i+1)); echo $i > "$0"; sleep 0.02; done`

// aCounter is a program that counts in a file as long as it isn't stopped, and its number.
func aCounter(t *testing.T) (pid int, count func() int) {
	t.Helper()
	file := filepath.Join(t.TempDir(), "count")
	cmd := exec.Command("/bin/sh", "-c", counting, file)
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

// Never a signal to a number that stands for more than one program. (Only asked: sent, it would stop everything there is.)
func TestNeverMoreThanOneProgramStandsStill(t *testing.T) {
	for pid, want := range map[int]bool{-1: false, 0: false, 1: false, 2: true, -2: true, 40000: true, -40000: true} {
		if mayStop(pid) != want {
			t.Errorf("%d: %v", pid, !want)
		}
	}
}

// A program stands still and goes on where it was; and when Chimera ends meanwhile, something else has it go on.
func TestAProgramStandsStillAndGoesOn(t *testing.T) {
	pid, count := aCounter(t)
	if !counts(count, 5*time.Second) {
		t.Fatal("it doesn't count at all")
	}
	still := standStill([]int{-pid})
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
	if own, err := syscall.Getpgid(g.sh.Process.Pid); err != nil || own != g.sh.Process.Pid {
		t.Error("what ends Chimera's programs all at once would end its guard too")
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

// anOllama is a program that listens at a port as Ollama's server does, tells which models are loaded, and has one more of itself
// running for each model file.
const anOllama = `use IO::Socket::INET; $| = 1;
if ($ARGV[0] eq "serve") {
  my ($serve, $says, @files) = @ARGV;
  my $s = IO::Socket::INET->new(LocalAddr => "127.0.0.1", LocalPort => 0, Listen => 5, ReuseAddr => 1) or die "no socket: $!";
  for my $f (@files) { if (!fork) { close $s; exec "/usr/bin/perl", $0, "runner", "--model", $f, "--port", "1"; } }
  print $s->sockport, "\n";
  while (my $c = $s->accept) { my $l = <$c>; my $b = $l =~ m{/api/ps} ? $says : "{}"; print $c "HTTP/1.0 200 OK\r\nContent-Type: application/json\r\n\r\n$b"; close $c }
} else { sleep 100 }
`

// Of all that runs in an Ollama here, only the network's model stands still: not another program's model, nor another Ollama's.
func TestOnlyTheNetworksModelStandsStill(t *testing.T) {
	program := filepath.Join(t.TempDir(), "ollama")
	if err := os.WriteFile(program, []byte(anOllama), 0o755); err != nil {
		t.Fatal(err)
	}
	store := t.TempDir()
	t.Setenv("OLLAMA_MODELS", store)
	at := filepath.Join(store, "manifests", "registry.ollama.ai", "library", "bee")
	first, whole, else1 := strings.Repeat("a1", 32), strings.Repeat("b2", 32), strings.Repeat("c3", 32)
	config := strings.Repeat("e5", 32)
	for file, says := range map[string]string{
		filepath.Join(store, "blobs", "sha256-"+config): `{"model_format":"gguf"}`,
		filepath.Join(at, "1b"):                         `{"config":{"digest":"sha256:` + config + `"},"layers":[{"mediaType":"application/vnd.ollama.image.model","digest":"sha256:` + first + `"}]}`,
	} {
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(says), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	loaded := `{"models":[{"name":"bee:1b","digest":"` + strings.Repeat("d4", 32) + `"},{"name":"wasp:2b","digest":"` + whole + `"}]}`
	serve := func(files ...string) (port string, runs func(file string) int) {
		t.Helper()
		cmd := exec.Command("/usr/bin/perl", append([]string{program, "serve", loaded}, files...)...)
		newProcessGroup(cmd)
		out, err := cmd.StdoutPipe()
		if err != nil {
			t.Fatal(err)
		}
		if err := cmd.Start(); err != nil {
			t.Skip("no perl here:", err)
		}
		t.Cleanup(func() { killGroup(cmd); _ = cmd.Wait() })
		if port, err = bufio.NewReader(out).ReadString('\n'); err != nil {
			t.Fatal(err)
		}
		runs = func(file string) int {
			t.Helper()
			for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(30 * time.Millisecond) {
				for _, r := range runnersNow()[cmd.Process.Pid] {
					if strings.Contains(r.command, file) {
						return r.pid
					}
				}
			}
			t.Fatalf("%s doesn't run", file)
			return 0
		}
		return strings.TrimSpace(port), runs
	}
	bee, wasp, other := "/models/blobs/sha256-"+first, "/models/blobs/.ollama-split-"+whole[:12]+"-97/model-00001-of-00002.gguf", "/models/blobs/sha256-"+else1
	port, runs := serve(bee, wasp, other)
	alonePort, alone := serve(bee)
	pids := []int{runs(bee), runs(wasp), runs(other)}
	a := NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:"+port)
	step := func(id, model string, ollama bool) {
		a.node.mu.Lock()
		a.node.running[id] = &runningStep{ID: id, Model: model, ollama: ollama}
		a.node.mu.Unlock()
	}
	for _, c := range []struct {
		what string
		do   func()
		want []int
	}{
		{"nothing runs", func() {}, nil},
		{"a Head", func() { step("0", "", false) }, nil},
		{"a model that isn't one of these", func() { step("1", "moth:9b", true) }, nil},
		{"one by its file", func() { step("1", "bee:1b", true) }, pids[:1]},
		{"one by the folder that Ollama made for it", func() { step("1", "Wasp:2b", true) }, pids[1:2]},
		{"both", func() { step("2", "Bee:1b", true) }, pids[:2]},
	} {
		c.do()
		got := a.node.modelPrograms()
		if slices.Sort(got); !slices.Equal(got, slices.Sorted(slices.Values(c.want))) {
			t.Errorf("%s: %v stand still, want %v", c.what, got, c.want)
		}
	}
	// Alone in its Ollama it's the one, whatever its command line says.
	b := NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:"+alonePort)
	b.node.running["1"] = &runningStep{ID: "1", Model: "moth:9b", ollama: true}
	if got := b.node.modelPrograms(); !slices.Equal(got, []int{alone(bee)}) {
		t.Errorf("alone: %v", got)
	}
	// And one on another computer has none here.
	c := NewApp(t.TempDir(), 0, 0, "http://192.0.2.7:"+alonePort)
	c.node.running["1"] = &runningStep{ID: "1", Model: "bee:1b", ollama: true}
	if got := c.node.modelPrograms(); len(got) != 0 {
		t.Errorf("another computer's Ollama: %v", got)
	}
}

// A program that's asked to end while it stands still does so at once.
func TestAProgramThatStandsStillEnds(t *testing.T) {
	cmd := exec.Command("/bin/sh", "-c", `trap "exit 0" TERM; echo; `+whileItsTest+` sleep 0.05; done`) // puts its things away first, as a model's server does
	newProcessGroup(cmd)
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer killGroup(cmd)
	_, _ = bufio.NewReader(out).ReadString('\n') // it's ready to hear it
	ended := make(chan struct{})
	go func() { _ = cmd.Wait(); close(ended) }()
	if len(standStill([]int{-cmd.Process.Pid})) != 1 {
		t.Fatal("it doesn't stand still")
	}
	if err := terminateGroup(cmd); err != nil {
		t.Fatal(err)
	}
	select {
	case <-ended:
	case <-time.After(5 * time.Second):
		t.Error("it stands there still")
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
	// A second model works here for a while. When its step ends, the first one's still gives way.
	other, countOther := aCounter(t)
	a.engines.mu.Lock()
	a.engines.engines["reader"] = &engine{spec: EngineSpec{ID: "reader", Name: "Reader"}, status: "ready", cmd: &exec.Cmd{Process: &os.Process{Pid: other}}}
	a.engines.mu.Unlock()
	rs2 := &runningStep{ID: "s2", engine: "reader"}
	second := a.yours.begin(rs2, (&relay{}).waits)
	theirs(30, 90)
	until("waiting", func() bool { return a.yours.waits() != "" })
	theirs(3, 4)
	until("going on", func() bool { return a.yours.waits() == "" && counts(count, time.Second) })
	a.node.mu.Lock()
	a.node.running["s2"] = rs2 // from here on both programs are the network's
	a.node.mu.Unlock()
	theirs(30, 90)
	if got := a.node.modelPrograms(); len(got) != 2 || !slices.Contains(got, -pid) || !slices.Contains(got, -other) {
		t.Errorf("%v would stand still, want both engines with all that they started, -%d and -%d", got, pid, other)
	}
	until("both standing still", func() bool {
		return a.yours.waits() != "" && !counts(count, 200*time.Millisecond) && !counts(countOther, 200*time.Millisecond)
	})
	a.yours.mu.Lock()
	if !a.yours.guard.covers(a.yours.still) || len(a.yours.still) != 2 {
		t.Errorf("%v stand still, and the guard would only have others go on", a.yours.still)
	}
	a.yours.mu.Unlock()
	theirs(3, 4)
	until("both going on", func() bool {
		return a.yours.waits() == "" && counts(count, time.Second) && counts(countOther, time.Second)
	})
	a.node.mu.Lock()
	delete(a.node.running, "s2")
	a.node.mu.Unlock()
	if took := second(); took < time.Second {
		t.Errorf("the second one stood still for %v", took)
	}
	theirs(30, 90)
	name := a.config().DeviceName
	until("waiting", func() bool { return said() == "Waits: other programs on "+name+" need its graphics chip true" })
	until("standing still", func() bool { return !counts(count, 200*time.Millisecond) })
	if !strings.HasPrefix(a.yours.waits(), "Your own programs are using this computer's graphics chip.") || a.yours.stoodStill() <= 0 {
		t.Errorf("new work may begin: %q", a.yours.waits())
	}
	// A chat here begins: its person waits for that, so the model goes on at once, not at its next breath.
	chat := &generation{id: "own", status: "running", meta: genEvent{Type: "assigned", Local: true}}
	a.gens.mu.Lock()
	a.gens.gens["own"] = chat
	a.gens.mu.Unlock()
	from := time.Now()
	until("going on for a chat here", func() bool { return said() == "Goes on false" && counts(count, time.Second) })
	if took := time.Since(from); took > 5*time.Second {
		t.Errorf("a chat here waits %v for the model", took)
	}
	time.Sleep(4 * time.Second) // they still want the chip: a look at that comes after two seconds
	if !counts(count, 400*time.Millisecond) || a.yours.waits() != "" {
		t.Error("it stands still while a chat here is being answered")
	}
	a.gens.mu.Lock()
	delete(a.gens.gens, "own")
	a.gens.mu.Unlock()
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
	// Switched off, it works on whatever they do.
	a.updateConfig(func(c *Config) { c.YoursLast = true })
	a.node.mu.Lock()
	a.node.running["s1"] = rs
	a.node.mu.Unlock()
	stood = a.yours.begin(rs, out.waits)
	theirs(30, 90)
	time.Sleep(5 * time.Second)
	if took := stood(); took != 0 || !counts(count, time.Second) || a.yours.waits() != "" {
		t.Errorf("it gives way though it isn't to (%v)", took)
	}
}

// Many steps are over in seconds. Where a card doesn't say who uses it, a look is due once a minute, whichever step runs then: the
// model of a short one stands still as well.
func TestShortStepsGiveWayToo(t *testing.T) {
	pid, count := aCounter(t)
	load := filepath.Join(t.TempDir(), "sys.json")
	card := func(gpu int) {
		t.Helper()
		if err := os.WriteFile(load, []byte(fmt.Sprintf(`{"load":{"gpu":%d,"cpu":5,"mem":40,"others":-1}}`, gpu)), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	card(5)
	t.Setenv("CHIMERA_SYSINFO", load)
	a := NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:1")
	step := func(took time.Duration) {
		rs := &runningStep{ID: "s1", engine: "writer"}
		a.node.mu.Lock()
		a.node.running["s1"] = rs
		a.node.mu.Unlock()
		done := a.yours.begin(rs, (&relay{}).waits)
		time.Sleep(took)
		a.node.mu.Lock()
		delete(a.node.running, "s1")
		a.node.ranAt = time.Now()
		a.node.mu.Unlock()
		done()
	}
	// Its first step ever isn't held up at once. (Nothing could be stopped yet: a look between two steps would come of it.)
	if step(1500 * time.Millisecond); a.yours.look(0) {
		t.Error("a look within the first seconds")
	}
	a.engines.mu.Lock()
	a.engines.engines["writer"] = &engine{spec: EngineSpec{ID: "writer", Name: "Writer"}, status: "ready", cmd: &exec.Cmd{Process: &os.Process{Pid: pid}}}
	a.engines.mu.Unlock()
	due := func(in time.Duration) {
		a.yours.mu.Lock()
		a.yours.knows.ask, a.yours.cant = time.Now().Add(in), true // the model before this one couldn't stand still
		a.yours.mu.Unlock()
	}
	due(4 * time.Second) // most of the minute is over
	steps := 0
	for from := time.Now(); a.yours.stoodStill() == 0 && time.Since(from) < 12*time.Second; steps++ {
		step(1500 * time.Millisecond)
	}
	if steps < 3 || a.yours.stoodStill() == 0 {
		t.Errorf("after %d steps in a row the model has stood still for %v", steps, a.yours.stoodStill())
	}
	// Nobody else wanted the chip. So it isn't asked again for a minute, whatever steps come.
	due(0)
	step(3500 * time.Millisecond)
	was := a.yours.stoodStill()
	if step(3 * time.Second); a.yours.stoodStill() != was {
		t.Errorf("each step stands still for a look: %v, and then %v", was, a.yours.stoodStill())
	}
	if !counts(count, 5*time.Second) {
		t.Error("it was left standing still")
	}
	if a.yours.look(0) {
		t.Error("a look between two steps, though the model can stand still")
	}
}

// yoursNet is a network of two: this person's computer, and one that lends (w, "FX4"), whose other programs take what theirs says.
type yoursNet struct {
	t        *testing.T
	hub      *Hub
	me, lent *App
	ollama   *thinkOllama
	load     string
}

func newYoursNet(t *testing.T) *yoursNet { t.Helper(); return newYoursNetOn(t, 0) }

// newYoursNetOn is one whose lending computer has a card that says who uses it (others: 0), or that doesn't (-1).
func newYoursNetOn(t *testing.T, others int) *yoursNet {
	t.Helper()
	n := &yoursNet{t: t, load: filepath.Join(t.TempDir(), "sys.json")}
	n.card(0, others)
	t.Setenv("CHIMERA_SYSINFO", n.load)
	n.hub = helperTestHub(t)
	hubSrv := httptest.NewServer(n.hub.routes())
	t.Cleanup(hubSrv.Close)
	n.me = NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:1")
	n.me.updateConfig(func(c *Config) { c.HubAddress, c.Token, c.DeviceName, c.Owner = hubSrv.URL, "tok-a", "Studio", "Sam" })
	n.lent, _, n.ollama = lendingApp(t, func(s *EngineSpec) { s.Lend, s.ParamsB = true, 125 })
	n.lent.updateConfig(func(c *Config) { c.HubAddress, c.Token, c.DeviceName, c.Owner = hubSrv.URL, "tok-w", "FX4", "Sam" })
	n.hub.mu.Lock()
	n.hub.st.Devices["a"] = &hubDevice{ID: "a", Name: "Studio", Owner: "Sam", Token: "tok-a", online: true, lastSeen: time.Now()}
	n.hub.st.Devices["w"] = &hubDevice{ID: "w", Name: "FX4", Owner: "Sam", Token: "tok-w", lastSeen: time.Now()}
	n.hub.tokens["tok-a"], n.hub.tokens["tok-w"] = "a", "w"
	n.hub.mu.Unlock()
	go n.lent.node.membershipLoop()
	go n.lent.loadLoop()
	t.Cleanup(func() { n.lent.quitOnce.Do(func() { close(n.lent.quit) }) })
	if err := n.lent.node.Connect(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { n.lent.node.Disconnect("now") })
	return n
}

func (n *yoursNet) theirs(share int) { n.t.Helper(); n.card(share, share) }

// card is the same where it doesn't say whose work that is: others is -1 then.
func (n *yoursNet) card(gpu, others int) {
	n.t.Helper()
	if err := os.WriteFile(n.load+".new", []byte(fmt.Sprintf(`{"load":{"gpu":%d,"cpu":5,"mem":40,"others":%d}}`, gpu, others)), 0o644); err != nil {
		n.t.Fatal(err)
	}
	if err := os.Rename(n.load+".new", n.load); err != nil {
		n.t.Fatal(err)
	}
}

// host says whether something is so of the lending computer, as the host has it.
func (n *yoursNet) host(ok func(d *hubDevice) bool) bool {
	n.hub.mu.Lock()
	defer n.hub.mu.Unlock()
	return ok(n.hub.st.Devices["w"])
}

// still is since when the step that runs there has stood still, as the host has it.
func (n *yoursNet) still() (since time.Time) {
	n.hub.mu.Lock()
	defer n.hub.mu.Unlock()
	for _, st := range n.hub.steps {
		if st.Status == "running" && st.Assigned == "w" {
			since = st.stillAt
		}
	}
	return since
}

// held is the longest that a step stood still in all, as the host was told at its end.
func (n *yoursNet) held() (ms int64) {
	n.hub.mu.Lock()
	defer n.hub.mu.Unlock()
	for _, st := range n.hub.steps {
		ms = max(ms, st.Stats.HeldMS)
	}
	return ms
}

func (n *yoursNet) until(what string, ok func() bool) {
	n.t.Helper()
	for end := time.Now().Add(20 * time.Second); !ok(); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) {
			n.t.Fatalf("not %s", what)
		}
	}
}

// ask has the lending computer write a reply, and says what its asker reads of how it goes, and how long the reply is so far.
func (n *yoursNet) ask(words, model string) (gen *generation, told func() string, length func() int) {
	n.t.Helper()
	gen, err := n.me.gens.Start(chatReq{Message: words, Model: model, Target: "w", Thinking: "off"})
	if err != nil {
		n.t.Fatal(err)
	}
	_, ch := gen.Subscribe()
	var mu sync.Mutex
	var said []string
	letters := 0
	go func() {
		for ev := range ch {
			mu.Lock()
			if ev.Type == "status" {
				said = append(said, ev.Reason)
			}
			letters += len(ev.Content)
			mu.Unlock()
		}
	}()
	return gen, func() string { mu.Lock(); defer mu.Unlock(); return strings.Join(said, " | ") }, func() int { mu.Lock(); defer mu.Unlock(); return letters }
}

// came checks a reply that has ended.
func (n *yoursNet) came(gen *generation, want string) {
	n.t.Helper()
	s, _ := n.me.sessions.Get(gen.sessionID)
	if m := s.Messages[len(s.Messages)-1]; m.Status != "" || m.Error != "" || m.Content != want || m.Device != "FX4" {
		n.t.Errorf("the reply has %d letters, want %d: %q %q on %s", len(m.Content), len(want), m.Status, m.Error, m.Device)
	}
}

// From end to end: a reply that another computer writes stands still while that computer's person needs it, its asker reads why,
// and it goes on without a word lost. A new step for that computer waits meanwhile, and goes there once it's free.
func TestAReplyWaitsForAnotherComputersPerson(t *testing.T) {
	n := newYoursNet(t)
	n.until("offering its engine", func() bool {
		return n.host(func(d *hubDevice) bool { return d.lending && hasModel(d.models, "fake") })
	})
	const counted = ", it stands in a warehouse" // the stand-in then counts enough words for a speed to be noted
	gen, told, length := n.ask("slow please"+counted, "fake")
	n.until("writing", func() bool { return length() > 20 })
	if !n.still().IsZero() {
		t.Error("the host has it standing still while it writes")
	}
	n.theirs(90)
	n.until("waiting", func() bool { return strings.Contains(told(), "Waits: other programs on FX4 need its graphics chip") })
	time.Sleep(400 * time.Millisecond) // what was on its way
	at, since := length(), n.still()
	time.Sleep(1200 * time.Millisecond)
	if n := length(); n != at || at > 1000 {
		t.Errorf("it writes on: %d, then %d", at, n)
	}
	n.until("told of it", func() bool {
		return n.host(func(d *hubDevice) bool { return d.givesWay && !d.lending && d.lendsSoon })
	})
	n.hub.mu.Lock()
	view := n.hub.snapshotLocked(n.hub.st.Devices["a"])
	n.hub.mu.Unlock()
	if !slices.ContainsFunc(view.Devices, func(d DeviceView) bool { return d.ID == "w" && d.GivesWay }) {
		t.Error("the Network page isn't told of it")
	}
	second, _, _ := n.ask("hello there"+counted, "fake") // for that computer alone: it waits, and isn't refused
	time.Sleep(1200 * time.Millisecond)
	if l := length(); l != at || !n.host(func(d *hubDevice) bool { return n.hub.activeLocked(d.ID) == 1 }) {
		t.Errorf("a new step begins there: %d", l)
	}
	if now := n.still(); since.IsZero() || !now.Equal(since) {
		t.Errorf("it has stood still since %v, and then since %v: it would never go to another computer", since, now)
	}
	n.theirs(0)
	waitSaved(t, n.me, gen)
	waitSaved(t, n.me, second)
	n.came(gen, strings.Repeat("w ", 600)+"Hello there.")
	n.came(second, "Hello there.")
	if s := told(); !strings.HasSuffix(s, "Goes on") {
		t.Errorf("its asker reads %q", s)
	}
	n.lent.perf.mu.Lock()
	runs := n.lent.perf.m[normModel("engine:fake")].Runs
	n.lent.perf.mu.Unlock()
	if runs != 1 { // the second reply's alone: the first was slower than its model is
		t.Errorf("speeds were noted from %d replies, want 1", runs)
	}
	if held := n.held(); held < 2000 || held > 20000 {
		t.Errorf("the host hears that it stood still for %d ms", held)
	}
	if rest := n.lent.node.idleFor(); rest <= 0 || rest > time.Minute {
		t.Errorf("nothing of the network's has run there for %v", rest)
	}
	// With nothing of the network's there, its person's programs keep new work away all the same.
	n.lent.node.mu.Lock()
	n.lent.node.ranAt = time.Now().Add(-time.Hour)
	n.lent.node.mu.Unlock()
	n.theirs(90)
	n.until("kept for its person", func() bool { return n.host(func(d *hubDevice) bool { return d.givesWay && !d.lending }) })
	n.theirs(0)
	n.until("lending again", func() bool { return n.host(func(d *hubDevice) bool { return !d.givesWay && d.lending }) })
}

// Where nothing can stand still (Windows; an Ollama of another account's), a reply is written to its end. The next one waits all the
// same, also when one step comes right after the other, until the person there is done. Its card doesn't say who uses it either.
func TestTheNextStepWaitsWhereNothingStandsStill(t *testing.T) {
	was := runnersNow
	runnersNow = func() map[int][]ollamaRunner { return nil }
	t.Cleanup(func() { runnersNow = was })
	n := newYoursNetOn(t, -1)
	n.ollama.next("", "", "", 40)
	answers := n.ollama.srv.Config.Handler
	n.ollama.srv.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/chat" {
			for i := 0; i < 40 && r.Context().Err() == nil; i++ {
				fmt.Fprintf(w, "%s\n", mustJSON(map[string]any{"message": map[string]string{"role": "assistant", "content": "w "}, "done": false}))
				w.(http.Flusher).Flush()
				time.Sleep(60 * time.Millisecond)
			}
		}
		answers.ServeHTTP(w, r)
	})
	n.until("offering its models", func() bool {
		return n.host(func(d *hubDevice) bool { return d.lending && hasModel(d.models, "qwen3:14b") })
	})
	first, _, _ := n.ask("one", "qwen3:14b")
	waitSaved(t, n.me, first)
	n.lent.yours.mu.Lock()
	n.lent.yours.knows.ask = time.Now() // the minute is over
	n.lent.yours.mu.Unlock()
	n.card(90, -1)
	second, _, _ := n.ask("two", "qwen3:14b")
	third, _, length := n.ask("three", "qwen3:14b")
	waitSaved(t, n.me, second)
	n.until("giving way", func() bool {
		return n.host(func(d *hubDevice) bool { return d.givesWay && !d.lending && d.lendsSoon })
	})
	time.Sleep(3 * time.Second)
	if !n.host(func(d *hubDevice) bool { return d.givesWay && n.hub.activeLocked(d.ID) == 0 }) || length() > 0 {
		t.Errorf("the next one begins there all the same (%d letters)", length())
	}
	n.lent.yours.mu.Lock()
	n.lent.yours.saw = n.lent.yours.saw.Add(-time.Minute) // a load's average takes a while (heard)
	n.lent.yours.mu.Unlock()
	n.card(0, -1)
	waitSaved(t, n.me, third)
	for _, gen := range []*generation{first, second, third} {
		n.came(gen, strings.Repeat("w ", 40))
	}
	if held := n.held(); held != 0 {
		t.Errorf("something stood still for %d ms", held)
	}
}

// The same with a model in Ollama: it's Ollama's program for that model that stands still, and only a reply that was never held up
// says how fast the model is.
func TestAReplyFromOllamaWaitsToo(t *testing.T) {
	n := newYoursNet(t)
	pid, count := aCounter(t) // plays the program that runs the model: a word for each time it has counted on
	was := runnersNow
	runnersNow = func() map[int][]ollamaRunner {
		return map[int][]ollamaRunner{os.Getpid(): {{pid, "ollama runner --model x"}}}
	}
	t.Cleanup(func() { runnersNow = was })
	answers := n.ollama.srv.Config.Handler
	n.ollama.next("", "", "", 200)
	n.ollama.srv.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/chat" {
			for from, at := count(), 0; at < 200; time.Sleep(5 * time.Millisecond) {
				if now := min(count()-from, 200); now > at && r.Context().Err() == nil { // several at once on a busy computer
					fmt.Fprintf(w, "%s\n", mustJSON(map[string]any{"message": map[string]string{"role": "assistant", "content": strings.Repeat("w ", now-at)}, "done": false}))
					at = now
					w.(http.Flusher).Flush()
				} else if r.Context().Err() != nil {
					return
				}
			}
		}
		answers.ServeHTTP(w, r)
	})
	n.until("offering its models", func() bool {
		return n.host(func(d *hubDevice) bool { return d.lending && hasModel(d.models, "qwen3:14b") })
	})
	noted := func() int {
		n.lent.perf.mu.Lock()
		defer n.lent.perf.mu.Unlock()
		return n.lent.perf.m["qwen3:14b"].Runs
	}
	before := noted()
	gen, told, length := n.ask("hello", "qwen3:14b")
	n.until("writing", func() bool { return length() > 10 })
	n.theirs(90)
	n.until("waiting", func() bool { return strings.Contains(told(), "Waits: other programs on FX4 need its graphics chip") })
	time.Sleep(400 * time.Millisecond)
	at := length()
	time.Sleep(1200 * time.Millisecond)
	if l := length(); l != at {
		t.Errorf("it writes on: %d, then %d", at, l)
	}
	n.theirs(0)
	waitSaved(t, n.me, gen)
	if held := n.held(); held < 2000 || held > 20000 {
		t.Errorf("the host hears that it stood still for %d ms", held)
	}
	if got := noted(); got != before {
		t.Errorf("its speed was noted from a reply that was held up")
	}
	n.came(gen, strings.Repeat("w ", 200))
	gen, _, _ = n.ask("hello again", "qwen3:14b")
	waitSaved(t, n.me, gen)
	n.came(gen, strings.Repeat("w ", 200))
	if got := noted(); got != before+1 {
		t.Errorf("speeds were noted from %d replies, want 1", got-before)
	}
}
