package main

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

// ioreg's list of the GPU's users as an M3 Ultra gives it, names made up.
const gpuUsers1 = `+-o AGXDeviceUserClient  <class AGXDeviceUserClient, id 0x100001354, !registered, !matched, active, busy 0, retain 5>
    {
      "AppUsage" = ()
      "IOUserClientCreator" = "pid 181, runningboardd"
    }

+-o AGXDeviceUserClient  <class AGXDeviceUserClient, id 0x1000014bc, !registered, !matched, active, busy 0, retain 5>
    {
      "AppUsage" = ({"API"="Metal","lastSubmittedTime"=1370902933001125,"accumulatedGPUTime"=84000000000},{"API"="Metal","lastSubmittedTime"=1173335275218583,"accumulatedGPUTime"=1000000000})
      "IOUserClientCreator" = "pid 173, WindowServer"
      "CommandQueueCount" = 4
    }

+-o AGXDeviceUserClient  <class AGXDeviceUserClient, id 0x1000014bd, !registered, !matched, active, busy 0, retain 5>
    {
      "IOUserClientCreator" = "pid 900, llama-server"
      "AppUsage" = ({"API"="Metal","lastSubmittedTime"=5,"accumulatedGPUTime"=500000000})
    }

+-o AGXDeviceUserClient  <class AGXDeviceUserClient, id 0x1000014be, !registered, !matched, active, busy 0, retain 5>
    {
      "AppUsage" = ({"API"="Metal","lastSubmittedTime"=5,"accumulatedGPUTime"=250000000})
      "IOUserClientCreator" = "pid 900, llama-server"
    }
`

const psLines = `    1     0   0.1 /sbin/launchd
  173     1   0.7 /System/Library/PrivateFrameworks/SkyLight.framework/Resources/WindowServer
  500     1   3.0 /Applications/Chimera.app/Contents/MacOS/chimera
  640   500   1.0 /bin/sh
  900   640  88.0 /opt/tools/bin/llama-server
  700     1   0.0 /Applications/Ollama.app/Contents/MacOS/Ollama
  710   700   0.0 /Applications/Ollama.app/Contents/Resources/ollama
  711   710 100.0 /Applications/Ollama.app/Contents/Resources/ollama
  800     1 240.0 /Applications/Blender 5.app/Contents/MacOS/Blender
    x     1   0.0 broken
`

// Who uses a Mac's graphics: each program's time between two looks, Chimera's own and Ollama's apart.
func TestAMacsLoadIsReadByProgram(t *testing.T) {
	was := parseGPUTimes(gpuUsers1)
	if want := map[int]uint64{181: 0, 173: 85e9, 900: 750e6}; !reflect.DeepEqual(was, want) {
		t.Fatalf("read %v, want %v", was, want) // an entry's own order doesn't matter, and two of one program add up
	}
	ps := parseProcs(psLines)
	if len(ps) != 9 || ps[8].name != "Blender" || ps[4].ppid != 640 || ps[8].cpu != 240 {
		t.Fatalf("ps: %+v", ps)
	}
	ours := chimeraPIDs(ps, 500)
	for pid, want := range map[int]bool{500: true, 640: true, 900: true, 700: true, 710: true, 711: true, 800: false, 173: false, 1: false} {
		if ours[pid] != want {
			t.Errorf("pid %d is Chimera's: %v, want %v", pid, ours[pid], want)
		}
	}
	// In two seconds: a model here half the time, Blender (which only just started) a quarter, the desktop a tenth.
	now := map[int]uint64{181: 0, 173: 85e9 + 200e6, 900: 750e6 + 1000e6, 800: 500e6}
	if all, others := gpuShares(was, now, 2*time.Second, ours); all != 85 || others != 35 {
		t.Errorf("used %d%%, %d%% by others; want 85 and 35", all, others)
	}
	// A number used again by another program, and one gone, count for nothing; work side by side stops at 100.
	if all, others := gpuShares(was, map[int]uint64{173: 5}, time.Second, ours); all != 0 || others != 0 {
		t.Errorf("a program with an old one's number: %d, %d", all, others)
	}
	if all, others := gpuShares(was, map[int]uint64{900: 750e6 + 900e6, 800: 900e6}, time.Second, ours); all != 100 || others != 90 {
		t.Errorf("side by side: %d, %d", all, others)
	}
	if all, _ := gpuShares(was, now, 0, ours); all != -1 {
		t.Errorf("no time passed: %d", all)
	}
	if n := parseGPUBusy(`"PerformanceStatistics" = {"Device Utilization %"=41,"Renderer Utilization %"=90}`); n != 41 {
		t.Errorf("busy %d", n)
	}
	if n := parseGPUBusy("nothing here"); n != -1 {
		t.Errorf("a Mac that doesn't say is %d%% busy", n)
	}
	vm := "Mach Virtual Memory Statistics: (page size of 16384 bytes)\nPages free: 100.\nAnonymous pages: 1000.\nPages wired down: 300.\nPages purgeable: 100.\nPages occupied by compressor: 50.\n"
	if used := vmStatUsed(vm); used != 1250*16384 {
		t.Errorf("memory in use: %v", used)
	}
	if n := percent(vmStatUsed("nothing"), 1000); n != -1 {
		t.Errorf("memory that can't be read: %d", n)
	}
}

// A PC's: nvidia-smi's words, the AMD driver's files, Linux's own counts, and a card left asleep.
func TestAPCsLoadIsRead(t *testing.T) {
	if l, ok := parseNvidia("13, 1024, 16384, 45\n97, 14900, 16384, 78\n"); !ok || l.GPU != 97 || l.VRAM != 91 || l.Temp != 78 {
		t.Errorf("the busiest of two cards: %+v %v", l, ok)
	}
	if l, ok := parseNvidia("[N/A], 1024, 16384, 45\n"); ok {
		t.Errorf("a card that doesn't say: %+v", l)
	}
	if l, ok := parseNvidia("5, [N/A], [N/A], [N/A]"); !ok || l.GPU != 5 || l.VRAM != 0 || l.Temp != 0 {
		t.Errorf("only how busy it is: %+v %v", l, ok)
	}
	if l, ok := parseNvidia("57, 12900, 16384, 58, 210, 2100\n"); !ok || l.GPU != 57 || l.VRAM != 79 || l.Temp != 58 || l.Clock != 10 {
		t.Errorf("a card that runs slowly: %+v %v", l, ok)
	}
	if l, ok := parseNvidia("57, 12900, 16384, 58, [N/A], [N/A]\n"); !ok || l.GPU != 57 || l.Clock != 0 {
		t.Errorf("one that doesn't say how fast it runs: %+v %v", l, ok)
	}
	if _, ok := parseNvidia(""); ok {
		t.Error("no card, and still a load")
	}
	head := "# gpu         pid   type     sm    mem    enc    dec    jpg    ofa    command \n# Idx           #    C/G      %      %      %      %      %      %    name \n"
	by := parseNvidiaUsers(head + "    0       1234     C     60     40      -      -      -      -    ollama         \n    0       4321     G     31      5      -      -      -      -    game           \n    0       4322     G      -      -      -      -      -      -    Xorg           \n")
	if want := map[int]int{1234: 60, 4321: 31, 4322: 0}; !reflect.DeepEqual(by, want) {
		t.Errorf("its users: %v", by)
	}
	if by := parseNvidiaUsers(head + "    0          -     -      -      -      -      -      -      -    -              \n"); by == nil || len(by) != 0 {
		t.Errorf("nobody uses it: %v", by)
	}
	for _, out := range []string{"", head, "Not supported on the device(s)\nFailed to process command line.\n"} {
		if by := parseNvidiaUsers(out); by != nil {
			t.Errorf("a driver that doesn't say who (%q) said %v", out, by)
		}
	}
	busy, total, ok := parseProcStat("cpu  100 0 50 800 40 0 10 0 25 0\ncpu0 1 2 3 4\n")
	if !ok || busy != 160 || total != 1000 {
		t.Errorf("/proc/stat: %d of %d %v", busy, total, ok)
	}
	if _, _, ok := parseProcStat("intr 5"); ok {
		t.Error("a file that isn't /proc/stat was read")
	}
	if n := parseMeminfo("MemTotal:       32000000 kB\nMemFree:  1 kB\nMemAvailable:   8000000 kB\n"); n != 75 {
		t.Errorf("/proc/meminfo: %d", n)
	}
	if n := parseMeminfo("MemTotal: 5 kB\n"); n != -1 {
		t.Errorf("without what's available: %d", n)
	}

	root := t.TempDir()
	put := func(name, words string) {
		t.Helper()
		p := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(words+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if _, ok := amdLinuxLoad(filepath.Join(root, "drm")); ok {
		t.Error("no AMD card, and still a load")
	}
	put("drm/card1/device/gpu_busy_percent", "62")
	put("drm/card1/device/mem_info_vram_used", "4000")
	put("drm/card1/device/mem_info_vram_total", "8000")
	if l, ok := amdLinuxLoad(filepath.Join(root, "drm")); !ok || l.GPU != 62 || l.VRAM != 50 || l.Clock != 0 {
		t.Errorf("an AMD card: %+v, %v", l, ok)
	}
	put("drm/card1/device/pp_dpm_sclk", "0: 300Mhz\n1: 608Mhz *\n2: 1500Mhz")
	if l, _ := amdLinuxLoad(filepath.Join(root, "drm")); l.GPU != 62 || l.Clock != 41 {
		t.Errorf("one that says how fast it runs: %+v", l)
	}
	for steps, want := range map[string]int{"": 0, "0: 300Mhz\n1: 608Mhz\n": 0, "nothing\n": 0, "0: 1500Mhz *": 100} {
		if got := amdClock(steps); got != want {
			t.Errorf("%q: %d%%, want %d", steps, got, want)
		}
	}

	pci := filepath.Join(root, "pci")
	if nvidiaAsleep(pci) {
		t.Error("no NVIDIA card, and it sleeps")
	}
	put("pci/0000:00:02.0/vendor", "0x8086")
	put("pci/0000:00:02.0/class", "0x030000")
	put("pci/0000:00:02.0/power/runtime_status", "active")
	put("pci/0000:01:00.1/vendor", "0x10de") // the card's sound
	put("pci/0000:01:00.1/class", "0x040300")
	put("pci/0000:01:00.1/power/runtime_status", "active")
	put("pci/0000:01:00.0/vendor", "0x10de")
	put("pci/0000:01:00.0/class", "0x030000")
	put("pci/0000:01:00.0/power/runtime_status", "suspended")
	if !nvidiaAsleep(pci) {
		t.Error("a sleeping card would be woken")
	}
	put("pci/0000:01:00.0/power/runtime_status", "active")
	if nvidiaAsleep(pci) {
		t.Error("a card at work is taken for a sleeping one")
	}
}

// What's shown is the last few readings' average, and nothing is known before the first.
func TestALoadIsSmoothedOverAFewReadings(t *testing.T) {
	var m loadMeter
	if m.Now() != nil {
		t.Fatal("a load before the first reading")
	}
	m.add(Load{GPU: 100, CPU: 90, Mem: 10, Others: 100})
	m.add(Load{GPU: 90, CPU: -1, Mem: 20, Others: 60})
	m.add(Load{GPU: 0, CPU: 20, Mem: 30, Others: 0})
	m.add(Load{GPU: 60, CPU: 40, Mem: 40, VRAM: 7, Temp: 66, Others: 0})
	if l := m.Now(); *l != (Load{GPU: 50, CPU: 30, Mem: 40, VRAM: 7, Temp: 66, Others: 20}) {
		t.Errorf("%+v", *l)
	}
	m.add(Load{GPU: -1, CPU: 40, Mem: 40, Others: -1})
	m.add(Load{GPU: -1, CPU: 40, Mem: 40, Others: -1})
	m.add(Load{GPU: -1, CPU: 40, Mem: 40, Others: -1})
	if l := m.Now(); l.GPU != -1 || l.Others != -1 {
		t.Errorf("a GPU that can't be read any more: %+v", *l)
	}
	m.forget()
	if m.Now() != nil {
		t.Error("a load from a network it left")
	}
}

// A computer a test makes up has the load it says, never this one's own.
func TestAMadeUpComputersLoad(t *testing.T) {
	p := filepath.Join(t.TempDir(), "sys.json")
	t.Setenv("CHIMERA_SYSINFO", p)
	var m loadMeter
	for words, want := range map[string]int{`{"os":"Linux"}`: -9, `{"os":"Linux","load":{"gpu":44,"cpu":3,"mem":50,"others":40}}`: 44, `broken`: -9} {
		if err := os.WriteFile(p, []byte(words), 0o644); err != nil {
			t.Fatal(err)
		}
		l, ok := m.read(SysInfo{})
		if ok != (want != -9) || ok && l.GPU != want {
			t.Errorf("%s: %+v %v", words, l, ok)
		}
	}
}

// The real thing, on the computer the tests run on: whole numbers from 0 to 100, or -1 for what it can't say.
func TestThisComputersLoadIsRead(t *testing.T) {
	t.Setenv("CHIMERA_SYSINFO", "")
	var m loadMeter
	sys := detectSysInfo()
	l, ok := m.read(sys)
	for range 3 {
		if ok {
			break
		}
		time.Sleep(300 * time.Millisecond) // what a program did is the difference between two looks
		l, ok = m.read(sys)
	}
	if !ok {
		t.Fatal("no reading after four looks")
	}
	for what, v := range map[string]int{"gpu": l.GPU, "cpu": l.CPU, "mem": l.Mem, "others": l.Others} {
		if v < -1 || v > 100 {
			t.Errorf("%s: %d", what, v)
		}
	}
	if l.CPU < 0 || l.Mem < 1 {
		t.Errorf("a computer running this test has a processor and memory in use: %+v", l)
	}
	if l.Others > l.GPU {
		t.Errorf("others use more than all together: %+v", l)
	}
	t.Logf("%+v", l)
}

// A heartbeat brings a computer's load and the hub passes it to everyone; an older Chimera says nothing.
func TestTheHubPassesLoadsOn(t *testing.T) {
	h := helperTestHub(t)
	d := lender("b", "Laptop", "Bob", midM)
	h.st.Devices["b"] = d
	d.online = false // so the heartbeat is what brings it back
	d.Joined = time.Date(2026, 10, 24, 3, 49, 8, 0, time.FixedZone("", -5*3600))
	beat := func(body string) DeviceView {
		t.Helper()
		rr := httptest.NewRecorder()
		h.handleHeartbeat(rr, httptest.NewRequest("POST", "/v1/heartbeat", strings.NewReader(body)), d)
		var snap NetSnapshot
		if err := json.Unmarshal(rr.Body.Bytes(), &snap); err != nil || rr.Code != 200 {
			t.Fatalf("%d %v %s", rr.Code, err, rr.Body)
		}
		for _, v := range snap.Devices {
			if v.ID == "b" {
				return v
			}
		}
		t.Fatal("it isn't in the network's list")
		return DeviceView{}
	}
	hb := heartbeatReq{Name: "Laptop", Lending: true, Slots: 1, OllamaOK: true, Models: []ModelInfo{midM}, Load: &Load{GPU: 70, CPU: 12, Mem: 55, Others: 64}}
	b, _ := json.Marshal(hb)
	if v := beat(string(b)); v.Load == nil || *v.Load != *hb.Load || v.Elsewhere != 70 { // no step runs there, so all it does is its own
		t.Errorf("%+v, busy with something else %d", v.Load, v.Elsewhere)
	} else if !v.Joined.Equal(d.Joined) { // the page's colors go by it
		t.Errorf("it joined at %s, not %s", v.Joined, d.Joined)
	}
	hb.Load = nil
	if b, _ = json.Marshal(hb); strings.Contains(string(b), "others") {
		t.Errorf("a computer with nothing to say said %s", b)
	}
	if v := beat(string(b)); v.Load != nil || v.Elsewhere != 0 {
		t.Errorf("an older Chimera's load: %+v, %d", v.Load, v.Elsewhere)
	}
	d.load = &Load{GPU: 70, Others: 64}
	d.lastSeen = time.Now().Add(-time.Hour)
	if v := h.snapshotLocked(nil).Devices[0]; v.Load != nil || v.Elsewhere != 0 {
		t.Errorf("a computer that's off: %+v, %d", v.Load, v.Elsewhere)
	}
}

// The whole way: a computer in a network reads its load, its heartbeat carries it to a real hub, and it
// comes back to every computer's page. Out of a network it isn't read at all.
func TestAComputersLoadReachesTheNetwork(t *testing.T) {
	p := filepath.Join(t.TempDir(), "sys.json")
	if err := os.WriteFile(p, []byte(`{"load":{"gpu":81,"cpu":20,"mem":60,"others":77}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CHIMERA_SYSINFO", p)
	alone := NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:1")
	t.Cleanup(func() { alone.quitOnce.Do(func() { close(alone.quit) }) })
	go alone.loadLoop()
	r := newReachRig(t)
	go r.app.loadLoop()
	waitFor(t, "its first reading", func() bool { return r.app.load.Now() != nil })
	defer r.app.unsubscribe(r.app.subscribe()) // somebody looks at its page: loads are told nobody else (beat.go)
	if !r.beat(t) {
		t.Fatal("the heartbeat didn't reach the hub")
	}
	ds := r.app.node.devices()
	if len(ds) != 1 || ds[0].Load == nil || *ds[0].Load != (Load{GPU: 81, CPU: 20, Mem: 60, Others: 77}) || ds[0].Elsewhere != 81 {
		t.Fatalf("the network's list: %+v", ds)
	}
	if l := alone.load.Now(); l != nil {
		t.Errorf("a computer in no network read its load: %+v", *l)
	}
}

// Busy with something else: other programs using enough of the GPU to matter, or its own person's
// chats; never the network's own work, nor what a step just finished leaves on the meter.
func TestWhatCountsAsBusyWithSomethingElse(t *testing.T) {
	h := helperTestHub(t)
	d := lender("b", "Laptop", "Bob", midM)
	h.st.Devices["b"] = d
	long := time.Now().Add(-time.Hour)
	for _, c := range []struct {
		name string
		load *Load
		last time.Time
		busy bool
		want int
		head string // a Head's step there: "running", or how long ago one ended
	}{
		{"nothing said", nil, long, false, 0, ""},
		{"its desktop being drawn", &Load{GPU: 9, Others: 9}, long, false, 0, ""},
		{"an idle laptop's desktop, its graphics at a slow clock", &Load{GPU: 38, Others: 28}, long, false, 0, ""},
		{"a game", &Load{GPU: 80, Others: 78}, long, false, 80, ""},
		{"a light step there, the programs counted a moment before it", &Load{GPU: 30, Others: 71}, time.Now(), true, 0, ""},
		{"a game while a step runs there", &Load{GPU: 100, Others: 64}, time.Now(), true, 64, ""},
		{"PC: other programs while a step runs there, which its driver only guesses at", &Load{GPU: 85, Others: 61}, time.Now(), true, 0, ""},
		{"PC: the same just after", &Load{GPU: 77, Others: 58}, time.Now().Add(-5 * time.Second), false, 0, ""},
		{"PC: a game", &Load{GPU: 80, Others: 78}, long, false, 80, ""},
		{"a step that has been running there for an hour", &Load{GPU: 98, Others: 3}, long, true, 0, ""},
		{"a step that has just finished", &Load{GPU: 60, Others: 3}, time.Now().Add(-5 * time.Second), false, 0, ""},
		{"a chat of its own person's", &Load{GPU: 95, Others: 2}, long, false, 95, ""},
		{"a card that doesn't say whose work it is", &Load{GPU: 88, Others: -1}, long, false, 88, ""},
		{"the same with a step there", &Load{GPU: 88, Others: -1}, time.Now(), true, 0, ""},
		{"one that can't be read", &Load{GPU: -1, CPU: 90, Others: -1}, long, false, 0, ""},
		{"a Head's own server at work for the network", &Load{GPU: 97, Others: 95}, long, true, 0, "running"},
		{"the same just after", &Load{GPU: 60, Others: 58}, long, false, 0, "5s"},
		{"and once it has long ended", &Load{GPU: 97, Others: 95}, long, false, 97, "2m"},
	} {
		d.load, d.lastWork, d.lastHead, d.Info.OS = c.load, c.last, time.Time{}, "macOS"
		if strings.HasPrefix(c.name, "PC: ") {
			d.Info.OS = "Linux"
		}
		h.steps = map[string]*hubStep{}
		if c.busy {
			h.steps["s"] = &hubStep{ID: "s", Assigned: "b", Status: "running"}
		}
		if c.head == "running" {
			h.steps["s"].Kind = "run_plugin"
		} else if c.head != "" {
			ago, err := time.ParseDuration(c.head)
			if err != nil {
				t.Fatal(err)
			}
			st := &hubStep{ID: "p", Kind: "run_plugin", Assigned: "b", Status: "running"}
			h.finishLocked(st, d, "done", "")
			if d.lastHead.IsZero() {
				t.Fatal("a Head that finished there isn't remembered")
			}
			d.lastHead = d.lastHead.Add(-ago)
		}
		if got := h.elsewhereLocked(d); got != c.want {
			t.Errorf("%s: %d, want %d", c.name, got, c.want)
		}
	}
}

// Of two alike computers the one that's busy with something else is passed over, whatever the step
// is chosen by; it still gets the step when it's the only one, or when its model is much the bigger.
func TestStepsGoToAComputerThatIsntBusy(t *testing.T) {
	quick := midM
	quick.Loaded = true // so the busy one would win if nobody looked at its load
	quickHydra := hydraM
	quickHydra.Loaded = true
	msg := `"messages":[{"role":"user","content":"hello"}]`
	for name, body := range map[string]string{
		"a chat with Best available": `{` + msg + `}`,
		"the largest model":          `{` + msg + `,"prefer":"largest"}`,
		"the fastest model":          `{` + msg + `,"prefer":"fastest"}`,
		"a long task's step":         `{` + msg + `,"prefer":"worker","task_id":"t"}`,
		"a model by its name":        `{` + msg + `,"model":"mid:8b"}`,
		"a step for the helper":      `{` + msg + `,"prefer":"fastest","need_ctx":3000,"prefer_model":"hydra:1.0"}`,
	} {
		for _, busy := range []bool{false, true} {
			h := helperTestHub(t)
			asker := &hubDevice{ID: "a", Name: "Asker", Owner: "Ana", online: true, lastSeen: time.Now()}
			h.st.Devices["a"] = asker
			h.st.Devices["busy"], h.st.Devices["free"] = lender("busy", "Desk", "Bob", quick, quickHydra), lender("free", "Shelf", "Bob", midM, hydraM)
			if busy {
				h.st.Devices["busy"].load = &Load{GPU: 99, CPU: 40, Mem: 50, Others: 97}
			}
			h.st.Devices["free"].load = &Load{GPU: 6, CPU: 2, Mem: 20, Others: 6}
			for _, id := range []string{"busy", "free"} {
				h.waiters[id] = &waiter{deviceID: id, ch: make(chan *hubStep, 1)}
			}
			want := "busy"
			if busy {
				want = "free"
			}
			if st, rr := submitStep(t, h, asker, body); st == nil || st.Assigned != want {
				t.Errorf("%s, the first computer busy with something else %v: went to %q, want %q (%d %s)", name, busy, assignedOf(st), want, rr.Code, rr.Body)
			}
		}
	}

	// The only one lending gets it, busy or not; so does one whose model is much the bigger.
	h := helperTestHub(t)
	asker := &hubDevice{ID: "a", Name: "Asker", Owner: "Ana", online: true, lastSeen: time.Now()}
	h.st.Devices["a"], h.st.Devices["busy"] = asker, lender("busy", "Desk", "Bob", bigM)
	h.st.Devices["busy"].load = &Load{GPU: 100, Others: 100}
	h.waiters["busy"] = &waiter{deviceID: "busy", ch: make(chan *hubStep, 1)}
	if st, _ := submitStep(t, h, asker, `{`+msg+`}`); assignedOf(st) != "busy" {
		t.Errorf("the only computer lending didn't get the step: %q", assignedOf(st))
	}
	h.steps = map[string]*hubStep{}
	h.st.Devices["free"] = lender("free", "Shelf", "Bob", midM)
	for _, id := range []string{"busy", "free"} {
		h.waiters[id] = &waiter{deviceID: id, ch: make(chan *hubStep, 1)}
	}
	if st, _ := submitStep(t, h, asker, `{`+msg+`,"prefer":"largest"}`); assignedOf(st) != "busy" {
		t.Errorf("a 70B on a busy computer is still the largest beside an 8B: %q", assignedOf(st))
	}

	// A Head's step: the computer that isn't busy, of two with the Head.
	h, _ = testHubWithPlugins(t, shadowPlugin)
	step := &hubStep{Kind: "run_plugin", Plugin: shadowPlugin.ID, RequesterOwner: "Ana", Exclude: map[string]bool{}}
	_, free, ok := h.fits(h.st.Devices["w"], step)
	h.st.Devices["w"].load = &Load{GPU: 90, Others: 90}
	_, busy, ok2 := h.fits(h.st.Devices["w"], step)
	if !ok || !ok2 || busy >= free {
		t.Errorf("a Head on a busy computer scores %v (%v), on a free one %v (%v)", busy, ok2, free, ok)
	}
}

func assignedOf(st *hubStep) string {
	if st == nil {
		return "(nowhere)"
	}
	return st.Assigned
}

// An engine's jobs: to the free computers first, the busy one only when there's no other, and the
// model is told which that is. The computer that checks a drawing is a free one too.
func TestJobsGoToAComputerThatIsntBusy(t *testing.T) {
	first, second := pc("a", "Desk", j27), pc("b", "Shelf", j27)
	ts, b := newJobBench(t, first, second)
	run := func(want string) {
		t.Helper()
		b.mu.Lock()
		b.got = nil
		b.mu.Unlock()
		if res, _, bad := toolCall(t, ts, "start_jobs", `{"jobs":[{"task":"one"}]}`); bad {
			t.Fatal(res)
		}
		toolCall(t, ts, "job_results", `{"wait_seconds":10}`)
		if got := b.targets(); len(got) != 1 || got[0] != want {
			t.Errorf("the job went to %v, want %s", got, want)
		}
	}
	busy := func(a, bb int) {
		b.mu.Lock()
		defer b.mu.Unlock()
		b.ds[0].Elsewhere, b.ds[1].Elsewhere = a, bb
	}
	busy(80, 0)
	run("b")
	busy(0, 80)
	run("a")
	busy(80, 80)
	b.mu.Lock()
	b.ds[1].Busy = 1 // and a step of someone's
	b.mu.Unlock()
	run("a")
	if words := rosterWords([]DeviceView{{Name: "Desk", OllamaOK: true, Elsewhere: 80, Models: []ModelInfo{j27}}, {Name: "Shelf", OllamaOK: true, Models: []ModelInfo{j27}}}, nil); !strings.Contains(words, "- Desk, busy with the person's own work now (80% of it), so a job there goes slowly and slows that work too: big:27b") || !strings.Contains(words, "- Shelf: big:27b") {
		t.Errorf("the model is told:\n%s", words)
	}

	sees := ModelInfo{Name: "qwen3.8:27b", Caps: []string{"completion", "vision"}}
	desk, shelf := pc("a", "Desk", sees), pc("b", "Shelf", sees)
	desk.Can, shelf.Can, desk.Elsewhere = []string{"images"}, []string{"images"}, 60
	if got := characterCheckersIn([]DeviceView{desk, shelf}, "me", "Sam", false, characterChecker{}); len(got) != 2 || got[0].Name != "Shelf" {
		t.Errorf("a drawing is checked by %v", got)
	}
}

// The library's own re-tests wait for a computer nobody is using.
func TestTheLibraryWaitsForAnIdleComputer(t *testing.T) {
	h := helperTestHub(t)
	h.st.VerifyIdleMin = 5
	d := lender("b", "Laptop", "Bob", midM)
	d.lastWork = time.Now().Add(-time.Hour)
	h.st.Devices["b"] = d
	for _, c := range []struct {
		others int
		looked bool
	}{{90, false}, {4, true}} {
		d.load = &Load{GPU: c.others, Others: c.others}
		h.lib.lastIdle = time.Time{}
		h.mu.Lock()
		h.libraryTickLocked(time.Now())
		h.mu.Unlock()
		if looked := !h.lib.lastIdle.IsZero(); looked != c.looked {
			t.Errorf("with %d%% of its GPU used by other programs it counts as idle: %v", c.others, looked)
		}
	}
}

// The page's meters (testdata/web_load_test.js, with Node), whose amber starts where the hub's choice does.
func TestThePageShowsEachComputersLoad(t *testing.T) {
	app, err := os.ReadFile("web/app.js")
	if err != nil {
		t.Fatal(err)
	}
	if want := fmt.Sprintf("const LOAD_MINDS = %d;", loadMinds); !strings.Contains(string(app), want) {
		t.Errorf("the page doesn't say %q", want)
	}
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("no Node to run the page's code with")
	}
	out, err := exec.Command(node, "testdata/web_load_test.js").CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	t.Log(strings.TrimSpace(string(out)))
}

// What a card's time is worth: next to nothing at the speed of rest, all of it from half its top speed on.
func TestASlowCardsTimeIsWorthLess(t *testing.T) {
	for _, c := range []struct{ clock, n, want int }{{0, 57, 57}, {10, 57, 11}, {30, 40, 24}, {50, 95, 95}, {90, 95, 95}, {10, 0, 0}, {10, -1, -1}} {
		if got := (Load{Clock: c.clock}).strength(c.n); got != c.want {
			t.Errorf("%d%% of the time at %d%% of the speed: %d, want %d", c.n, c.clock, got, c.want)
		}
	}
}

// A desktop being drawn is nobody's work, a game that was started from it is its person's.
func TestADesktopIsNobodysWork(t *testing.T) {
	type one struct {
		ppid int
		name string
	}
	all := map[int]one{1: {0, "systemd"}, 500: {1, "chimera"}, 510: {500, "llama-server"}, 700: {1, "gnome-shell"}, 710: {700, "game"}, 720: {1, "Xwayland"}, 730: {700, "ollama"}, 740: {1, "dwm.exe"}, 750: {1, "WindowServer"}, 760: {1, "blender"}}
	of := func(pid int) (int, string, bool) { p, ok := all[pid]; return p.ppid, p.name, ok }
	got := nobodysWork([]int{510, 700, 710, 720, 730, 740, 750, 760, 999}, 500, of)
	for pid, want := range map[int]bool{510: true, 700: true, 710: false, 720: true, 730: true, 740: true, 750: true, 760: false, 999: false} {
		if got[pid] != want {
			t.Errorf("%s: nobody's work %v, want %v", all[pid].name, got[pid], want)
		}
	}
}
