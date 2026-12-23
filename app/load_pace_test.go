package main

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

// Whose work a program's is comes out the same asked for a few programs as with a list of all of them.
func TestWhoseWorkAProgramsIs(t *testing.T) {
	all := map[int]proc{}
	for _, p := range parseProcs(psLines) {
		all[p.pid] = p
	}
	asked := 0
	of := func(pid int) (int, string, bool) { asked++; p, ok := all[pid]; return p.ppid, p.name, ok }
	want := chimeraPIDs(parseProcs(psLines), 500)
	var pids []int
	for pid := range all {
		pids = append(pids, pid)
	}
	got := chimerasAmong(append(pids, 4242), 500, of)
	for pid := range all {
		if got[pid] != want[pid] {
			t.Errorf("pid %d is Chimera's: %v, want %v", pid, got[pid], want[pid])
		}
	}
	if got[4242] {
		t.Error("a program that has ended is Chimera's")
	}
	asked = 0
	if got := chimerasAmong([]int{900}, 500, of); !got[900] || asked != 2 {
		t.Errorf("one program: %v, asked about %d", got, asked)
	}
	loop := func(pid int) (int, string, bool) { return pid%2 + 10, "round", true } // 10 and 11 are each other's parent
	if got := chimerasAmong([]int{10}, 500, loop); got[10] {
		t.Error("two programs that are each other's parent are Chimera's")
	}
	if got := working(map[int]uint64{1: 5, 2: 5}, map[int]uint64{1: 5, 2: 6, 3: 1}); len(got) != 2 {
		t.Errorf("at work: %v", got)
	}
}

func TestALinuxProgramsParentAndName(t *testing.T) {
	for in, want := range map[string]proc{
		"900 (ollama) S 640 900 640 0 -1":              {ppid: 640, name: "ollama"},
		"901 (a (strange) name) R 12 901 640 0 -1":     {ppid: 12, name: "a (strange) name"},
		"902 (Web Content) S 3 902 640 34816 902 4194": {ppid: 3, name: "Web Content"},
	} {
		if ppid, name, ok := parseProcPidStat(in); !ok || ppid != want.ppid || name != want.name {
			t.Errorf("%q: %d %q %v", in, ppid, name, ok)
		}
	}
	for _, in := range []string{"", "900 ollama S 640", "900 (ollama)", "900 (ollama) S x"} {
		if _, _, ok := parseProcPidStat(in); ok {
			t.Errorf("%q was read", in)
		}
	}
}

// Read all the time, a load is the last three readings' average; read now and then, a reading of 15
// seconds is enough by itself, except where it's only of one moment, which a flicker of the desktop fills.
func TestAReadingOfALongTimeStandsByItself(t *testing.T) {
	var m loadMeter
	at := func(covers time.Duration, moment bool, gpu, cpu int) {
		m.covers, m.moment = covers, moment
		m.add(Load{GPU: gpu, CPU: cpu, Others: gpu})
	}
	at(loadRest, false, 0, 10)
	at(loadRest, false, 60, 40)
	if l := m.Now(); l.GPU != 60 || l.CPU != 40 || l.Others != 60 {
		t.Errorf("a Mac's at rest: %+v", *l)
	}
	at(loadEvery, false, 90, 40)
	at(loadEvery, false, 90, 40)
	if l := m.Now(); l.GPU != 80 { // (60+90+90)/3
		t.Errorf("a Mac's watched closely since: %+v", *l)
	}
	m.forget()
	at(loadRest, true, 0, 10)
	at(loadRest, true, 0, 10)
	at(loadRest, true, 90, 40)
	if l := m.Now(); l.GPU != 30 || l.CPU != 40 {
		t.Errorf("a PC's, whose card was asked for one moment: %+v", *l)
	}
}

// At rest a whole reading comes every 15 seconds and a glance in between; every 4 while it matters; a card
// that does nothing and has to be asked by a program, every 30.
func TestHowOftenALoadIsRead(t *testing.T) {
	now := time.Now()
	for _, c := range []struct {
		name            string
		read, looked    time.Duration // ago
		quiet           int
		closely, asked  bool
		reading, glance bool
	}{
		{"just read", time.Second, time.Second, 0, false, false, false, false},
		{"a heartbeat later", 5 * time.Second, 5 * time.Second, 0, false, false, false, true},
		{"a glance since", 9 * time.Second, 2 * time.Second, 0, false, false, false, false},
		{"three heartbeats later", 15 * time.Second, 5 * time.Second, 0, false, false, true, false},
		{"a quiet card, three heartbeats later", 15 * time.Second, 5 * time.Second, 2, false, false, false, true},
		{"a quiet card, six heartbeats later", 30 * time.Second, 5 * time.Second, 5, false, false, true, false},
		{"closely, a heartbeat later", 3 * time.Second, 3 * time.Second, 0, true, false, false, false},
		{"closely, four seconds later", 4 * time.Second, 4 * time.Second, 5, true, false, true, false},
		{"somebody looks now", 2 * time.Second, 2 * time.Second, 5, false, true, true, false},
		{"and again at once", 200 * time.Millisecond, 200 * time.Millisecond, 0, true, true, false, false},
	} {
		m := loadMeter{readAt: now.Add(-c.read), lookedAt: now.Add(-c.looked), quiet: c.quiet}
		if reading, glance := m.due(c.closely, c.asked, now); reading != c.reading || glance != c.glance {
			t.Errorf("%s: reading %v, glance %v", c.name, reading, glance)
		}
	}
}

// Between readings, something that begins is noticed: enough of the processor or the GPU in use on any
// computer, and on one whose card has to be asked by a program, clearly more of the processor than before.
// It's read at once then, and the hub hears of it.
func TestAGlanceSeesSomethingBegin(t *testing.T) {
	var m loadMeter
	m.add(Load{GPU: 5, CPU: 10, Others: 5})
	for _, c := range []struct {
		name          string
		cpu, gpu      int
		known, begins bool
	}{
		{"nothing", 12, 5, true, false},
		{"a busy processor", loadNear, 5, true, true},
		{"a busy GPU", 12, loadNear, true, true},
		{"a Mac with a little more to do", 10 + loadBegins, 5, true, false},
		{"a card that isn't asked, and as little more to do", 10 + loadBegins - 1, -1, false, false},
		{"a card that isn't asked, and clearly more to do", 10 + loadBegins, -1, false, true},
		{"nothing that can be said", -1, -1, true, false},
	} {
		if got := m.begins(c.cpu, c.gpu, c.known); got != c.begins {
			t.Errorf("%s: something begins: %v", c.name, got)
		}
	}

	p := filepath.Join(t.TempDir(), "sys.json")
	say := func(words string) {
		if err := os.WriteFile(p, []byte(words), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("CHIMERA_SYSINFO", p)
	m = loadMeter{}
	say(`{"load":{"gpu":20,"cpu":3,"mem":60,"others":20}}`)
	m.lookNow(SysInfo{}, true, false, time.Now())
	say(`{"load":{"gpu":97,"cpu":30,"mem":60,"others":95}}`)
	if m.lookNow(SysInfo{}, false, false, time.Now().Add(loadGlance/2)) {
		t.Error("it looked again before a glance was due")
	}
	if !m.lookNow(SysInfo{}, false, false, time.Now().Add(loadGlance)) || m.Now().Others < loadMinds {
		t.Errorf("a game was started, and the hub doesn't hear of it: %+v", *m.Now())
	}
}

// An NVIDIA driver that never says who uses the card (Windows' own, and some laptops') is asked three
// times, then every ten minutes; and a card that does nothing isn't asked at all.
func TestADriverThatNeverSaysIsAskedSeldom(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in is a shell script")
	}
	dir := t.TempDir()
	count, words := filepath.Join(dir, "count"), filepath.Join(dir, "words")
	smi := filepath.Join(dir, "nvidia-smi")
	standInProgram(t, smi, count, "cat '"+words+"'")
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	say := func(s string) {
		if err := os.WriteFile(words, []byte("# gpu  pid  type  sm  mem  enc  dec  command\n"+s+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	say("Not supported on the device(s)")
	runOut(time.Minute, smi) // a new program's first start can take a busy Mac a while
	asked := func() int { return probesIn(count) - 1 }
	var m loadMeter
	now := time.Now()
	for i := range 10 {
		if got := m.nvidiaOthers(60, now.Add(time.Duration(i)*loadEvery)); got != -1 {
			t.Fatalf("others use %d of it", got)
		}
	}
	if asked() != 3 {
		t.Errorf("asked %d times in 40 seconds", asked())
	}
	now = now.Add(11 * time.Minute)
	if got := m.nvidiaOthers(0, now); got != 0 || asked() != 3 {
		t.Errorf("a card that does nothing: others use %d, asked %d times", got, asked())
	}
	say("    0  4242424   G   70   20    -    -   game")
	if got := m.nvidiaOthers(75, now); got != 70 || asked() != 4 {
		t.Errorf("it says now: others use %d, asked %d times", got, asked())
	}
}

// What the hub chooses by is told at once when it crosses the line, and read often when it's near it.
func TestTheHubHearsOfAFigureCrossingTheLine(t *testing.T) {
	quiet, near, game := &Load{GPU: 20, CPU: 5, Others: 20}, &Load{GPU: 49, CPU: 5, Others: 49}, &Load{GPU: 70, CPU: 30, Others: 66}
	if quiet.sides() != near.sides() || quiet.sides() == game.sides() || (*Load)(nil).sides() == quiet.sides() {
		t.Error("what crosses the line isn't told apart")
	}
	if (&Load{GPU: 70, Others: 66}).sides() == (&Load{GPU: 70, Others: 10}).sides() {
		t.Error("whose work it is doesn't count")
	}
	for l, want := range map[*Load]bool{quiet: false, near: true, game: true, {CPU: 35}: true, {GPU: -1, CPU: -1, Others: -1}: false} {
		var m loadMeter
		m.add(*l)
		if m.near() != want {
			t.Errorf("%+v is near the line: %v", *l, m.near())
		}
	}
	var none loadMeter
	if !none.near() {
		t.Error("with nothing read yet the next look has to come soon")
	}
}

// The whole way: a computer at rest that gets busy says so at once, not with its next heartbeat; and one
// whose page is opened reads its load for it.
func TestAComputerThatGetsBusySaysSoAtOnce(t *testing.T) {
	p := filepath.Join(t.TempDir(), "sys.json")
	say := func(words string) {
		if err := os.WriteFile(p, []byte(words), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	say(`{"load":{"gpu":2,"cpu":3,"mem":60,"others":2}}`)
	t.Setenv("CHIMERA_SYSINFO", p)
	r := newReachRig(t)
	old := beatEvery
	beatEvery = time.Minute // nothing comes by itself meanwhile
	done := make(chan struct{})
	t.Cleanup(func() {
		r.app.quitOnce.Do(func() { close(r.app.quit) })
		<-done
		<-done
		beatEvery = old
	})
	go func() { r.app.loadLoop(); done <- struct{}{} }()
	go func() { r.app.node.membershipLoop(); done <- struct{}{} }()
	id := r.app.config().DeviceID
	hubsWord := func() *Load {
		r.hub.mu.Lock()
		defer r.hub.mu.Unlock()
		return r.hub.st.Devices[id].load
	}
	waitFor(t, "the first reading at the hub", func() bool { return hubsWord() != nil })
	say(`{"load":{"gpu":97,"cpu":30,"mem":60,"others":95}}`)
	waitWithin(t, "the hub to hear of it", 4*loadGlance, func() bool {
		r.app.load.turn.give() // as each heartbeat would
		l := hubsWord()
		return l != nil && l.Others >= loadMinds
	})

	say(`{"load":{"gpu":96,"cpu":31,"mem":61,"others":94}}`)
	time.Sleep(1100 * time.Millisecond)
	defer r.app.unsubscribe(r.app.subscribe())
	waitFor(t, "a reading for the page that was opened", func() bool { return hubsWord().Mem == 61 })
}

// Nothing is started to read a Mac's load, and what's read is what ioreg, ps and vm_stat say.
func TestAMacsLoadIsReadWithoutStartingAnything(t *testing.T) {
	before, ok := macGPUTimes()
	if !ok {
		if _, err := os.Stat("/usr/sbin/ioreg"); err == nil {
			t.Fatal("macOS can't be asked directly here")
		}
		t.Skip("not a Mac")
	}
	theirs := parseGPUTimes(runOut(5*time.Second, "/usr/sbin/ioreg", "-r", "-l", "-w", "0", "-c", "AGXDeviceUserClient"))
	after, _ := macGPUTimes()
	missing := 0
	for pid, ns := range theirs {
		if b, ok := before[pid]; !ok {
			missing++ // it came in between
		} else if a, still := after[pid]; ns < b || still && ns > a {
			t.Errorf("program %d used %d ns by ioreg, and %d to %d by this", pid, ns, b, a)
		}
	}
	if len(theirs) > 0 && missing > len(theirs)/4 {
		t.Errorf("%d of ioreg's %d programs weren't there", missing, len(theirs))
	}
	mine, vm := macMemUsed(), vmStatUsed(runOut(5*time.Second, "/usr/bin/vm_stat"))
	if vm > 0 && (mine < vm*.97 || mine > vm*1.03) {
		t.Errorf("memory in use: %.0f, vm_stat says %.0f", mine, vm)
	}
	if ppid, name, ok := procOf(os.Getpid()); !ok || ppid != os.Getppid() || name == "" {
		t.Errorf("this program: parent %d (want %d), %q, %v", ppid, os.Getppid(), name, ok)
	}
	if _, _, ok := procOf(99999999); ok {
		t.Error("a program that isn't there")
	}
	if n := macGPUBusy(); n < -1 || n > 100 {
		t.Errorf("busy %d", n)
	}
	was := readCPU()
	for range 15 { // asked as often as macOS holds other counts back
		time.Sleep(20 * time.Millisecond)
		now := readCPU()
		if now.since(was) < 0 || now.total <= was.total || now.total-was.total > uint64(runtime.NumCPU())*200 {
			t.Fatalf("the processor's ticks: %+v, then %+v", was, now)
		}
		was = now
	}

	t.Setenv("CHIMERA_SYSINFO", "")
	var m loadMeter
	started := childrenSoFar(t)
	sys := SysInfo{RAMGB: 64}
	m.read(sys)
	time.Sleep(50 * time.Millisecond)
	m.read(sys)
	m.glance(time.Now())
	if now := childrenSoFar(t); now != started {
		t.Error("a program was started to read the load")
	}
}
