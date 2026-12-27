package main

// How hard each computer is working (the user's ask, Dec 21 2026: show the other computers' load on
// the Network page, "so chimera basically can read if a computer is busy or not based on that").
//
// A computer in a network reads its own load: on a Mac, macOS has the GPU time each program has used
// so far, so the difference between two looks is what each used meanwhile, and the processor's ticks
// and the memory's pages (load_darwin.go; where it can't be asked, ioreg, ps and vm_stat are); on a PC,
// nvidia-smi or the AMD driver's count, /proc or Windows' own calls. None of it needs an administrator.
// The heartbeat carries it to the hub, which shows every computer's to all of them (DeviceView) and
// chooses with it: a computer busy with something that isn't the network's work (elsewhereLocked)
// counts as slower (slowedBy), so a step goes to a free one first and to a busy one when it's the only
// one, or much the better. Lending stays the person's own switch: nothing here turns it off, and a
// computer on an older build, which sends no load, is chosen as before.
//
// It's read every loadEvery while it matters: somebody in the network looks at its computers, a step
// runs here, or the last reading came near loadMinds. The rest of the time a glance with each heartbeat
// is enough to see something begin (glance), and the whole reading comes every loadRest.

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	loadEvery  = 4 * time.Second
	loadSmooth = 3 // a load shown is the last few readings' average: one reply's pauses aren't idleness
	loadRest   = 15 * time.Second
	loadAsleep = 30 * time.Second // the same for a card that needs a program to be asked, once it did nothing twice
	loadGlance = 4 * time.Second  // between two glances at least
	loadNear   = loadMinds - 15   // from here on it's watched closely
	loadBegins = 8                // the processor with this much more to do than at the last reading: something began
	// A computer's GPU below this isn't busy: its desktop being drawn, a video. An idle laptop's GPU runs at a slow
	// clock, where drawing the desktop alone took up to 38 (FX4 and FX2, Dec 22 2026); a game or a render takes 80
	// and more.
	loadMinds = 50
	// How long after the network's last step there its GPU still shows that step.
	loadSettles = 30 * time.Second
	// A processor's own work is measured while none of the network's runs there, and counts for this long after.
	loadOwnKeeps = 10 * time.Minute
)

// Load is how hard a computer is working, each from 0 to 100; -1 where it can't be read.
type Load struct {
	GPU    int `json:"gpu"`            // its graphics chip or card
	CPU    int `json:"cpu"`            // all its cores together
	Mem    int `json:"mem"`            // memory in use
	VRAM   int `json:"vram,omitempty"` // a card's own memory in use
	Temp   int `json:"temp,omitempty"` // the card, in °C
	Others int `json:"others"`         // how much of the GPU programs other than Chimera's and Ollama's use
	// Clock is how fast a PC's card runs, in percent of its top speed; 0: it doesn't say (strength).
	Clock int `json:"clock,omitempty"`
	// Timing: Chimera is timing one of its models (timing.go), or was a moment ago. That gives way to any step at once.
	Timing bool `json:"timing,omitempty"`
}

// strength is how much of a card a share n of its time is worth. A card with little to do runs slowly, so that little takes more
// of its time than it would at full speed. A game that needs the card brings its clock up; half the top speed counts as all of it,
// since many never reach that. (It was made for a laptop whose model gave way to nobody, Dec 27 2026. That card ran at 71%, so it
// was something else: desktops, below.)
func (l Load) strength(n int) int {
	if n <= 0 || l.Clock <= 0 {
		return n
	}
	return min(n, n*2*l.Clock/100)
}

// loadReading is one reading, and the time it's the average of.
type loadReading struct {
	Load
	covers time.Duration
	moment bool // its GPU's figure is of one moment, as nvidia-smi gives it, not of that time
}

// loadMeter keeps this computer's load.
type loadMeter struct {
	mu   sync.Mutex
	last []loadReading // the newest readings

	turn   nudge // a heartbeat goes: time for a look, if one is due
	sooner nudge // somebody looks now, or the network's word is that somebody does

	// What follows is the loop's own.
	gpuNS    map[int]uint64 // a Mac's programs: the GPU time each had used by gpuAt, by its process
	gpuAt    time.Time
	cpu      cpuCount // what the processor had done by the last reading, and
	glanced  cpuCount // by the last glance
	readAt   time.Time
	lookedAt time.Time
	covers   time.Duration // what read's last reading is of
	moment   bool
	quiet    int       // readings in a row with nothing on a card that needs a program to be asked
	noUsers  int       // how often that program didn't say who uses the card
	askUsers time.Time // when to ask it again after that
}

// cpuCount is what the processor has done so far, in ticks: working, and in all.
type cpuCount struct {
	busy, total uint64
	known       bool
}

func readCPU() (c cpuCount) {
	if runtime.GOOS == "darwin" {
		c.busy, c.total, c.known = macTicks()
	} else {
		c.busy, c.total, c.known = cpuTicks()
	}
	return c
}

// since is how busy it was from then until now, 0 to 100, -1 when that can't be said.
func (c cpuCount) since(then cpuCount) int {
	if !c.known || !then.known || c.total <= then.total || c.busy < then.busy {
		return -1
	}
	return percent(float64(c.busy-then.busy), float64(c.total-then.total))
}

// Now is the computer's load, nil while it isn't known.
func (m *loadMeter) Now() *Load {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.last) == 0 {
		return nil
	}
	newest := m.last[len(m.last)-1]
	l := newest.Load
	l.GPU = m.meanLocked(newest.moment, func(x Load) int { return x.GPU })
	l.CPU = m.meanLocked(false, func(x Load) int { return x.CPU })
	l.Others = m.meanLocked(newest.moment, func(x Load) int { return x.Others })
	return &l
}

// meanLocked is the newest readings' average: the last few of them, whatever time they're of when each
// is of a moment, and else no more than the time those few take when they come one after the other.
func (m *loadMeter) meanLocked(moment bool, of func(Load) int) int {
	sum, n, covered := 0, 0, time.Duration(0)
	for i := len(m.last) - 1; i >= 0 && (moment || covered < loadSmooth*loadEvery); i-- {
		if v := of(m.last[i].Load); v >= 0 {
			sum, n = sum+v, n+1
		}
		covered += m.last[i].covers
	}
	if n == 0 {
		return -1
	}
	return int(math.Round(float64(sum) / float64(n)))
}

// add keeps what read gave.
func (m *loadMeter) add(l Load) {
	covers := m.covers
	if covers <= 0 {
		covers = loadEvery
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.last = append(m.last, loadReading{l, covers, m.moment})
	if len(m.last) > loadSmooth {
		m.last = append([]loadReading(nil), m.last[len(m.last)-loadSmooth:]...)
	}
}

func (m *loadMeter) forget() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.last, m.gpuNS, m.cpu, m.glanced = nil, nil, cpuCount{}, cpuCount{}
	m.readAt, m.lookedAt, m.covers, m.quiet = time.Time{}, time.Time{}, 0, 0
}

// near says whether the newest reading is near where a computer counts as busy with something else, or
// there's none yet: then the next one comes soon.
func (m *loadMeter) near() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.last) == 0 {
		return true
	}
	l := m.last[len(m.last)-1]
	return max(l.GPU, l.CPU, l.Others) >= loadNear
}

// sides says on which side of loadMinds each figure is that the hub chooses by: it hears at once when one
// crosses.
func (l *Load) sides() (s [4]bool) {
	if l != nil {
		s = [4]bool{true, l.GPU >= loadMinds, l.CPU >= loadMinds, l.Others >= loadMinds}
	}
	return s
}

// loadLoop reads this computer's load while it's in a network: nobody asks for it otherwise. The
// heartbeats give it its turns; only while the load is watched closely has it a clock of its own.
func (a *App) loadLoop() {
	m := &a.load
	asked := false // sooner than it's due
	for {
		var clock <-chan time.Time
		if !a.config().Joined() {
			m.forget()
		} else {
			closely := a.loadWatched() || m.near()
			if m.lookNow(a.sysInfo(), closely, asked, time.Now()) || asked {
				signal1(a.node.beatNow)
			}
			a.yours.heard(m.Now()) // with nothing of the network's running here, its person's programs show (yours.go)
			if closely = closely || m.near(); closely {
				clock = time.After(max(loadEvery-time.Since(m.readAt), 100*time.Millisecond))
			}
		}
		asked = false
		select {
		case <-a.quit:
			return
		case <-clock:
		case <-m.turn.C():
		case <-m.sooner.C():
			asked = true
		}
	}
}

// loadWatched says whether this computer's load matters now: somebody looks at the network's computers,
// or a step of the network's runs here.
func (a *App) loadWatched() bool {
	if a.watching() || a.node.beats.watched.Load() {
		return true
	}
	a.node.mu.Lock()
	defer a.node.mu.Unlock()
	return len(a.node.running) > 0
}

// due says what the meter does with a turn it gets now: a whole reading, a glance, or nothing yet.
func (m *loadMeter) due(closely, asked bool, now time.Time) (reading, glance bool) {
	const slack = 300 * time.Millisecond // a turn that comes a little early counts
	old := now.Sub(m.readAt.Add(-slack))
	switch {
	case asked:
		return old >= time.Second, false
	case closely:
		return old >= loadEvery, false
	case old >= loadAsleep, old >= loadRest && m.quiet < 2:
		return true, false
	}
	return false, now.Sub(m.lookedAt.Add(-slack)) >= loadGlance
}

// lookNow takes a reading if one is due, or when a glance shows that something begins, and says whether
// the hub should hear at once.
func (m *loadMeter) lookNow(sys SysInfo, closely, asked bool, now time.Time) bool {
	if reading, glance := m.due(closely, asked, now); !reading && !(glance && m.glance(now)) {
		return false
	}
	was := m.Now().sides()
	if l, ok := m.read(sys); ok {
		m.add(l)
	}
	return m.Now().sides() != was
}

// glance says whether something may have begun since the last look: only what costs next to nothing to
// ask, so what asks a program (nvidia-smi) waits for the processor to have more to do than a desktop's.
func (m *loadMeter) glance(now time.Time) bool {
	m.lookedAt = now
	if os.Getenv("CHIMERA_SYSINFO") != "" {
		return true // a made-up computer: its file is the whole reading
	}
	was := m.glanced
	m.glanced = readCPU()
	cpu := m.glanced.since(was)
	if runtime.GOOS == "darwin" {
		return m.begins(cpu, macGPUBusy(), true)
	}
	l, ok := amdLinuxLoad("/sys/class/drm")
	return m.begins(cpu, l.GPU, ok)
}

// begins says whether what a glance saw may be something that begins: enough of the processor or the GPU
// in use, and where the GPU says nothing by itself (known is false), clearly more of the processor than
// at the last reading.
func (m *loadMeter) begins(cpu, gpu int, known bool) bool {
	if max(cpu, gpu) >= loadNear {
		return true
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return !known && (len(m.last) == 0 || cpu >= max(m.last[len(m.last)-1].CPU, 0)+loadBegins)
}

// read takes one reading. It says false when there's nothing to tell yet: what a program or a
// processor did is the difference between two looks.
func (m *loadMeter) read(sys SysInfo) (Load, bool) {
	now := time.Now()
	m.covers, m.moment = 0, false
	if !m.readAt.IsZero() {
		m.covers = now.Sub(m.readAt)
	}
	m.readAt, m.lookedAt = now, now
	if path := os.Getenv("CHIMERA_SYSINFO"); path != "" { // a made-up computer has the load it says, never this one's
		b, _ := os.ReadFile(path)
		var s struct {
			Load *Load `json:"load"`
		}
		if json.Unmarshal(b, &s) != nil || s.Load == nil {
			return Load{}, false
		}
		return *s.Load, true
	}
	if runtime.GOOS == "darwin" {
		return m.readMac(sys, now)
	}
	return m.readPC(now)
}

// ---------- a Mac ----------

func (m *loadMeter) readMac(sys SysInfo, now time.Time) (Load, bool) {
	ns, ok := macGPUTimes()
	if !ok {
		return m.readMacByPrograms(sys, now)
	}
	l := Load{GPU: -1, CPU: -1, Mem: -1, Others: -1}
	cpu := readCPU()
	l.CPU = cpu.since(m.cpu)
	was, at := m.gpuNS, m.gpuAt
	m.cpu, m.gpuNS, m.gpuAt = cpu, ns, now
	switch {
	case len(ns) > 0 && was == nil:
		return l, false // the first look
	case len(ns) > 0:
		l.GPU, l.Others = gpuShares(was, ns, now.Sub(at), nobodysWork(working(was, ns), os.Getpid(), procs()))
	default: // a Mac whose driver doesn't say who: how busy it is now
		l.GPU, m.moment = macGPUBusy(), true
	}
	l.Mem = percent(macMemUsed(), sys.RAMGB*(1<<30))
	return l, true
}

// readMacByPrograms asks macOS's own programs, where macOS can't be asked directly (load_darwin.go).
func (m *loadMeter) readMacByPrograms(sys SysInfo, now time.Time) (Load, bool) {
	l := Load{GPU: -1, CPU: -1, Mem: -1, Others: -1}
	procs := parseProcs(runOut(3*time.Second, "/bin/ps", "-Axo", "pid=,ppid=,pcpu=,ucomm="))
	ns := parseGPUTimes(runOut(3*time.Second, "/usr/sbin/ioreg", "-r", "-l", "-w", "0", "-c", "AGXDeviceUserClient"))
	was, at := m.gpuNS, m.gpuAt
	m.gpuNS, m.gpuAt = ns, now
	switch {
	case len(ns) > 0 && was == nil:
		return l, false // the first look
	case len(ns) > 0:
		l.GPU, l.Others = gpuShares(was, ns, now.Sub(at), chimeraPIDs(procs, os.Getpid()))
	default: // a Mac whose driver doesn't say who: how busy it is now
		l.GPU, m.moment = parseGPUBusy(runOut(3*time.Second, "/usr/sbin/ioreg", "-r", "-d", "1", "-w", "0", "-c", "IOAccelerator")), true
	}
	if len(procs) > 0 {
		sum := 0.0
		for _, p := range procs {
			sum += p.cpu
		}
		l.CPU = percent(sum/100, float64(runtime.NumCPU()))
	}
	l.Mem = percent(vmStatUsed(runOut(3*time.Second, "/usr/bin/vm_stat")), sys.RAMGB*(1<<30))
	return l, true
}

// proc is one line of ps.
type proc struct {
	pid, ppid int
	cpu       float64
	name      string // its program, without the folder
}

func parseProcs(out string) []proc {
	var ps []proc
	for _, line := range strings.Split(out, "\n") {
		f := strings.Fields(line)
		if len(f) < 4 {
			continue
		}
		pid, err1 := strconv.Atoi(f[0])
		ppid, err2 := strconv.Atoi(f[1])
		cpu, err3 := strconv.ParseFloat(f[2], 64)
		if err1 != nil || err2 != nil || err3 != nil {
			continue
		}
		ps = append(ps, proc{pid, ppid, cpu, filepath.Base(strings.Join(f[3:], " "))})
	}
	return ps
}

// chimeraPIDs is the programs whose work is Chimera's: itself and all it started (engines, Heads,
// Blender, the hidden Chrome), and Ollama with its runners.
func chimeraPIDs(ps []proc, self int) map[int]bool {
	kids, ours := map[int][]int{}, map[int]bool{}
	var add func(pid int)
	add = func(pid int) {
		if ours[pid] {
			return
		}
		ours[pid] = true
		for _, k := range kids[pid] {
			add(k)
		}
	}
	for _, p := range ps {
		kids[p.ppid] = append(kids[p.ppid], p.pid)
	}
	add(self)
	for _, p := range ps {
		if isOllama(p.name) {
			add(p.pid)
		}
	}
	return ours
}

func isOllama(name string) bool {
	n := strings.ToLower(strings.TrimSuffix(name, ".exe"))
	return n == "ollama" || strings.HasPrefix(n, "ollama_")
}

// chimerasAmong is chimeraPIDs for a few programs: which of pids is Chimera, Ollama or something one of
// them started, asking (of gives a program's parent and name) only about them and those above them.
func chimerasAmong(pids []int, self int, of func(pid int) (ppid int, name string, ok bool)) map[int]bool {
	ours := map[int]bool{}
	var is func(pid, deep int) bool
	is = func(pid, deep int) bool {
		if pid == self {
			return true
		}
		if known, ok := ours[pid]; ok || pid <= 1 || deep > 64 {
			return known
		}
		ppid, name, ok := of(pid)
		ours[pid] = ok && (isOllama(name) || is(ppid, deep+1))
		return ours[pid]
	}
	for _, pid := range pids {
		ours[pid] = is(pid, 0)
	}
	return ours
}

// desktops are the programs that draw a computer's desktop, by their names (Linux cuts them at 15 letters). They draw most while
// something moves on it, Chimera's own lights as well. Beside a model on a laptop they had mostly 17 to 24% of the card, and the
// model kept giving way to them, half of the time; left out, the others' share there was 0 to 2% (Dec 27 2026).
var desktops = []string{"gnome-shell", "xorg", "xwayland", "mutter-x11-fram", "kwin_wayland", "kwin_x11", "plasmashell", "cinnamon", "muffin", "cosmic-comp",
	"sway", "hyprland", "weston", "labwc", "wayfire", "niri", "river", "xfwm4", "marco", "compiz", "picom", "dwm", "windowserver"}

// nobodysWork is which of pids use a card for nobody's work: Chimera's and Ollama's programs, and what draws the desktop. A program
// that the desktop started isn't one of them.
func nobodysWork(pids []int, self int, of func(pid int) (ppid int, name string, ok bool)) map[int]bool {
	none := chimerasAmong(pids, self, of)
	for _, pid := range pids {
		if _, name, ok := of(pid); ok && slices.Contains(desktops, strings.ToLower(strings.TrimSuffix(name, ".exe"))) {
			none[pid] = true
		}
	}
	return none
}

// working is the programs that used the GPU between two looks.
func working(was, now map[int]uint64) (pids []int) {
	for pid, n := range now {
		if n > was[pid] {
			pids = append(pids, pid)
		}
	}
	return pids
}

var (
	gpuTimeRe = regexp.MustCompile(`"accumulatedGPUTime"=(\d+)`)
	gpuUserRe = regexp.MustCompile(`"IOUserClientCreator" = "pid (\d+),`)
	gpuBusyRe = regexp.MustCompile(`"Device Utilization %"=(\d+)`)
)

// parseGPUTimes reads ioreg's list of the GPU's users: the nanoseconds of it each program has used.
func parseGPUTimes(out string) map[int]uint64 {
	by, pid, used := map[int]uint64{}, -1, uint64(0)
	note := func() {
		if pid >= 0 {
			by[pid] += used
		}
		pid, used = -1, 0
	}
	for _, line := range strings.Split(out, "\n") {
		switch g := gpuUserRe.FindStringSubmatch(line); {
		case g != nil:
			pid, _ = strconv.Atoi(g[1])
		case strings.Contains(line, "+-o "): // the next one
			note()
		case strings.Contains(line, `"AppUsage" =`):
			for _, g := range gpuTimeRe.FindAllStringSubmatch(line, -1) {
				n, _ := strconv.ParseUint(g[1], 10, 64)
				used += n
			}
		}
	}
	note()
	return by
}

func parseGPUBusy(out string) int {
	top := -1
	for _, g := range gpuBusyRe.FindAllStringSubmatch(out, -1) {
		n, _ := strconv.Atoi(g[1])
		top = max(top, min(n, 100))
	}
	return top
}

// gpuShares is how much of the GPU was used between two looks, and how much of that by programs that
// aren't ours. A program there only in the second look used all its time since.
func gpuShares(was, now map[int]uint64, took time.Duration, ours map[int]bool) (all, others int) {
	if took <= 0 {
		return -1, -1
	}
	var sum, rest float64
	for pid, n := range now {
		if n <= was[pid] { // it did nothing, or it's another program with an old one's number
			continue
		}
		used := float64(n - was[pid])
		sum += used
		if !ours[pid] {
			rest += used
		}
	}
	return percent(sum, float64(took)), percent(rest, float64(took))
}

// percent is part of whole, 0 to 100, -1 when there's nothing to tell.
func percent(part, whole float64) int {
	if whole <= 0 || part < 0 {
		return -1
	}
	return int(math.Round(math.Min(100, 100*part/whole)))
}

// vmStatUsed is the memory in use as macOS's Activity Monitor counts it: programs' own, wired and
// compressed. -1 when it can't be read.
func vmStatUsed(out string) float64 {
	own, ok := vmStatPages(out, "Anonymous pages", "Pages wired down", "Pages occupied by compressor")
	if !ok {
		return -1
	}
	drop, _ := vmStatPages(out, "Pages purgeable")
	return float64(own - drop)
}

// ---------- a PC ----------

func (m *loadMeter) readPC(now time.Time) (Load, bool) {
	l := Load{GPU: -1, CPU: -1, Mem: -1, Others: -1}
	was := m.cpu
	m.cpu, m.moment = readCPU(), true
	if m.cpu.known && !was.known {
		return l, false // the first look
	}
	l.CPU = m.cpu.since(was)
	l.Mem = memInUse()
	if nvidiaAsleep("/sys/bus/pci/devices") {
		l.GPU, l.Others = 0, 0
	} else if g, ok := cardLoad(); ok {
		l.GPU, l.VRAM, l.Temp, l.Clock = g.GPU, g.VRAM, g.Temp, g.Clock
		if g.nvidia {
			l.Others = m.nvidiaOthers(g.GPU, now)
		}
	}
	return l, true
}

// cardLoad asks a PC's card, by its driver.
func cardLoad() (l card, ok bool) {
	if l.Load, l.nvidia = parseNvidia(runOut(4*time.Second, "nvidia-smi", "--query-gpu=utilization.gpu,memory.used,memory.total,temperature.gpu,clocks.current.graphics,clocks.max.graphics", "--format=csv,noheader,nounits")); l.nvidia {
		return l, true
	}
	l.Load, ok = amdLinuxLoad("/sys/class/drm")
	return l, ok
}

type card struct {
	Load
	nvidia bool
}

// nvidiaOthers is how much of an NVIDIA card programs other than Chimera's use, -1 when its driver
// doesn't say. It asks nothing of a card that does nothing, and a driver that never says (Windows', and
// some laptops') only every ten minutes.
func (m *loadMeter) nvidiaOthers(gpu int, now time.Time) int {
	if gpu == 0 {
		m.quiet++
		return 0
	}
	m.quiet = 0
	if now.Before(m.askUsers) {
		return -1
	}
	by := parseNvidiaUsers(runOut(5*time.Second, "nvidia-smi", "pmon", "-c", "1", "-s", "u"))
	if by == nil {
		if m.noUsers++; m.noUsers >= 3 {
			m.askUsers = now.Add(10 * time.Minute)
		}
		return -1
	}
	m.noUsers = 0
	var users []int
	for pid, n := range by {
		if n > 0 {
			users = append(users, pid)
		}
	}
	ours := nobodysWork(users, os.Getpid(), procs())
	rest := 0
	for _, pid := range users {
		if !ours[pid] {
			rest += by[pid]
		}
	}
	return min(rest, 100)
}

// nvidiaAsleep says whether a Linux laptop has put its NVIDIA card to sleep. It has nothing to do then,
// and asking nvidia-smi would wake it up, every few seconds.
func nvidiaAsleep(root string) bool {
	cards, asleep := 0, 0
	devs, _ := filepath.Glob(filepath.Join(root, "*", "vendor"))
	for _, v := range devs {
		read := func(name string) string {
			b, _ := os.ReadFile(filepath.Join(filepath.Dir(v), name))
			return strings.TrimSpace(string(b))
		}
		if read("vendor") != "0x10de" || !strings.HasPrefix(read("class"), "0x03") { // NVIDIA, a display card
			continue
		}
		cards++
		if read("power/runtime_status") == "suspended" {
			asleep++
		}
	}
	return cards > 0 && asleep == cards
}

// parseNvidia reads nvidia-smi's line for each card: the busiest one's.
func parseNvidia(out string) (Load, bool) {
	best, ok := Load{GPU: -1}, false
	for _, line := range strings.Split(out, "\n") {
		f := strings.Split(line, ",")
		if len(f) < 4 {
			continue
		}
		num := func(i int) float64 {
			v, err := strconv.ParseFloat(strings.TrimSpace(f[i]), 64)
			if err != nil {
				return -1 // "[N/A]"
			}
			return v
		}
		if g := num(0); g >= 0 && int(g) > best.GPU {
			best, ok = Load{GPU: min(int(g), 100), VRAM: max(0, percent(num(1), num(2))), Temp: max(0, int(num(3)))}, true
			if len(f) > 5 && num(4) > 0 {
				best.Clock = max(0, percent(num(4), num(5)))
			}
		}
	}
	return best, ok
}

// parseNvidiaUsers reads nvidia-smi pmon: how much of a card each program uses, nil when the driver
// doesn't say.
func parseNvidiaUsers(out string) map[int]int {
	var by map[int]int
	for _, line := range strings.Split(out, "\n") {
		f := strings.Fields(line)
		if len(f) < 4 {
			continue
		}
		if _, err := strconv.Atoi(f[0]); err != nil { // a heading, or "Not supported on the device(s)"
			continue
		}
		if by == nil {
			by = map[int]int{} // it answered, if only to say nobody is using it ("-")
		}
		pid, err := strconv.Atoi(f[1])
		if err != nil {
			continue
		}
		n, _ := strconv.Atoi(f[3]) // "-": nothing
		by[pid] += n
	}
	return by
}

// amdLinuxLoad reads the amdgpu driver's own count of how busy a card and its memory are, and how fast it runs.
func amdLinuxLoad(root string) (l Load, ok bool) {
	num := func(path string) float64 {
		b, err := os.ReadFile(path)
		if err != nil {
			return -1
		}
		v, err := strconv.ParseFloat(strings.TrimSpace(string(b)), 64)
		if err != nil {
			return -1
		}
		return v
	}
	cards, _ := filepath.Glob(filepath.Join(root, "card*", "device", "gpu_busy_percent"))
	l.GPU = -1
	for _, c := range cards {
		if g := num(c); g >= 0 && int(g) > l.GPU {
			dev := filepath.Dir(c)
			steps, _ := os.ReadFile(filepath.Join(dev, "pp_dpm_sclk"))
			l, ok = Load{GPU: min(int(g), 100), VRAM: max(0, percent(num(filepath.Join(dev, "mem_info_vram_used")), num(filepath.Join(dev, "mem_info_vram_total")))),
				Clock: amdClock(string(steps))}, true
		}
	}
	return l, ok
}

// amdClock reads the speeds that a card can run at, slowest first, with a star at the one it runs at ("1: 608Mhz *"): how much
// of the fastest that is, in percent, 0 when it doesn't say.
func amdClock(steps string) int {
	var now, top float64
	for _, line := range strings.Split(steps, "\n") {
		f := strings.Fields(line)
		if len(f) < 2 {
			continue
		}
		v, err := strconv.ParseFloat(strings.TrimSuffix(strings.ToLower(f[1]), "mhz"), 64)
		if err != nil {
			continue
		}
		if top = max(top, v); f[len(f)-1] == "*" {
			now = v
		}
	}
	if now <= 0 {
		return 0
	}
	return max(0, percent(now, top))
}

// parseProcStat reads Linux's /proc/stat: the ticks its processor worked, and all of them.
func parseProcStat(out string) (busy, total uint64, ok bool) {
	line, _, _ := strings.Cut(out, "\n")
	f := strings.Fields(line)
	if len(f) < 5 || f[0] != "cpu" {
		return 0, 0, false
	}
	for i, s := range f[1:] {
		if i > 7 { // guests are counted in user already
			break
		}
		n, err := strconv.ParseUint(s, 10, 64)
		if err != nil {
			return 0, 0, false
		}
		total += n
		if i != 3 && i != 4 { // idle, and waiting for a drive
			busy += n
		}
	}
	return busy, total, true
}

// parseProcPidStat reads Linux's /proc/<pid>/stat: a program's parent and its name, which may hold
// anything, brackets and spaces too.
func parseProcPidStat(out string) (ppid int, name string, ok bool) {
	from, to := strings.IndexByte(out, '('), strings.LastIndexByte(out, ')')
	if from < 0 || to < from {
		return 0, "", false
	}
	f := strings.Fields(out[to+1:]) // its state, then its parent
	if len(f) < 2 {
		return 0, "", false
	}
	ppid, err := strconv.Atoi(f[1])
	return ppid, out[from+1 : to], err == nil
}

// parseMeminfo reads Linux's /proc/meminfo: how much of the memory programs couldn't have, -1 when
// it doesn't say.
func parseMeminfo(out string) int {
	var all, free float64 = 0, -1
	for _, line := range strings.Split(out, "\n") {
		f := strings.Fields(line)
		if len(f) < 2 {
			continue
		}
		v, _ := strconv.ParseFloat(f[1], 64)
		switch f[0] {
		case "MemTotal:":
			all = v
		case "MemAvailable:":
			free = v
		}
	}
	if free < 0 {
		return -1
	}
	return percent(all-free, all)
}

// ---------- the hub's choice ----------

// elsewhereLocked is how much of a computer something other than the network's work is using, 0 when
// it's free or its load isn't known: other programs, and while no step runs there, whatever its GPU is
// doing (a chat of its own person's, say).
func (h *Hub) elsewhereLocked(d *hubDevice) int {
	if d.load == nil || !h.onlineLocked(d) || h.headAtWorkLocked(d) {
		return 0
	}
	if time.Since(d.ownAt) < loadOwnKeeps && int(d.ownCPU+.5) >= loadMinds {
		return int(d.ownCPU + .5)
	}
	n := d.load.Others
	if d.load.GPU >= 0 {
		n = min(n, d.load.GPU) // on a PC the two are counted a moment apart: never more than there is
	}
	if h.ownNowLocked(d) && !d.load.Timing {
		n = max(n, d.load.GPU)
	} else if d.Info.OS != "macOS" {
		// Only macOS counts each program's time on the GPU. What a PC's driver says of its programs is rough:
		// doing a job of the network's, FX4 had other programs at up to 61 (Dec 22 2026), and so was passed
		// over for the next one, which is handed out the moment a job ends.
		return 0
	}
	if n < loadMinds {
		return 0
	}
	return n
}

// ownNowLocked says whether what d does now is its own: nothing of the network's runs there, or did a moment ago.
func (h *Hub) ownNowLocked(d *hubDevice) bool {
	return h.activeLocked(d.ID) == 0 && time.Since(d.lastWork) > loadSettles
}

// ownWorkLocked follows how busy d's processor is with its own work, by each heartbeat's load while none of
// the network's runs there: whose work a processor does isn't known otherwise, so what it did before a step
// counts while the step runs. (On Dec 22 2026 another program kept FX2's at 60 to 80%, its GPU nearly idle, and
// the Qwen4 there wrote 2 tokens a second instead of 41; every helper got its next job by its GPU alone.) A
// computer with nothing to do stays under 30. Smoothed over about 20 seconds: a program that starts isn't work.
func (h *Hub) ownWorkLocked(d *hubDevice) {
	if d.load == nil || d.load.CPU < 0 || d.load.Timing || !h.ownNowLocked(d) || h.headAtWorkLocked(d) {
		return
	}
	now := time.Now()
	if d.ownAt.IsZero() || now.Sub(d.ownAt) > loadOwnKeeps {
		d.ownCPU = float64(d.load.CPU)
	} else {
		d.ownCPU += (float64(d.load.CPU) - d.ownCPU) * min(now.Sub(d.ownAt).Seconds()/20, 1)
	}
	d.ownAt = now
}

// headAtWorkLocked says whether a Head runs on d for the network, or did a moment ago. A Head may use a
// server of its own that Chimera didn't start (ComfyUI, say), whose work looks like another program's.
func (h *Hub) headAtWorkLocked(d *hubDevice) bool {
	if time.Since(d.lastHead) < loadSettles {
		return true
	}
	for _, st := range h.steps {
		if st.Kind == "run_plugin" && st.Assigned == d.ID && (st.Status == "assigned" || st.Status == "running") {
			return true
		}
	}
	return false
}

// slowedBy is how many seconds something that takes secs should count as on a computer when other
// things use away (0 to 100) of it: longer, since they share it, and up to a minute besides, so that
// of two alike the free one is chosen and the other's person isn't slowed down either.
func slowedBy(secs float64, away int) float64 {
	return secs + (2*secs+60)*float64(away)/100
}

// sizedBy is what a model's size counts for there: up to half as much, so a much bigger model still
// wins, busy as its computer is.
func sizedBy(size float64, away int) float64 {
	return size * (1 - float64(away)/200)
}
