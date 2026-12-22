package main

// How hard each computer is working (the user's ask, Dec 21 2026: show the other computers' load on
// the Network page, "so chimera basically can read if a computer is busy or not based on that").
//
// A computer in a network reads its own load every loadEvery with ordinary commands: on a Mac, ioreg
// has the GPU time each program has used so far, so the difference between two looks is what each used
// meanwhile, and ps and vm_stat have the processor and the memory; on a PC, nvidia-smi or the AMD
// driver's count, /proc or Windows' own calls. None of it needs an administrator, and a look takes a
// few hundredths of a second. The heartbeat carries it to the hub, which shows every computer's to all
// of them (DeviceView) and chooses with it: a computer busy with something that isn't the network's
// work (elsewhereLocked) counts as slower (slowedBy), so a step goes to a free one first and to a busy
// one when it's the only one, or much the better. Lending stays the person's own switch: nothing here
// turns it off, and a computer on an older build, which sends no load, is chosen as before.

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	loadEvery  = 4 * time.Second
	loadSmooth = 3 // a load shown is the last few readings' average: one reply's pauses aren't idleness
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
}

// loadMeter keeps this computer's load.
type loadMeter struct {
	mu   sync.Mutex
	last []Load // the newest readings

	gpuNS     map[int]uint64 // a Mac's programs: the GPU time each had used by gpuAt, by its process
	gpuAt     time.Time
	cpuBusy   uint64 // what a PC's processor had done, in ticks
	cpuTotal  uint64
	cpuPolled bool
}

// Now is the computer's load, nil while it isn't known.
func (m *loadMeter) Now() *Load {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.last) == 0 {
		return nil
	}
	l := m.last[len(m.last)-1]
	l.GPU = m.meanLocked(func(x Load) int { return x.GPU })
	l.CPU = m.meanLocked(func(x Load) int { return x.CPU })
	l.Others = m.meanLocked(func(x Load) int { return x.Others })
	return &l
}

func (m *loadMeter) meanLocked(of func(Load) int) int {
	sum, n := 0, 0
	for _, l := range m.last {
		if v := of(l); v >= 0 {
			sum, n = sum+v, n+1
		}
	}
	if n == 0 {
		return -1
	}
	return int(math.Round(float64(sum) / float64(n)))
}

func (m *loadMeter) add(l Load) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.last = append(m.last, l)
	if len(m.last) > loadSmooth {
		m.last = m.last[len(m.last)-loadSmooth:]
	}
}

func (m *loadMeter) forget() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.last, m.gpuNS, m.cpuPolled = nil, nil, false
}

// loadLoop reads this computer's load while it's in a network: nobody asks for it otherwise.
func (a *App) loadLoop() {
	for {
		if !a.config().Joined() {
			a.load.forget()
		} else if l, ok := a.load.read(a.sysInfo()); ok {
			a.load.add(l)
		}
		select {
		case <-a.quit:
			return
		case <-time.After(loadEvery):
		}
	}
}

// read takes one reading. It says false when there's nothing to tell yet: what a program or a
// processor did is the difference between two looks.
func (m *loadMeter) read(sys SysInfo) (Load, bool) {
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
	switch runtime.GOOS {
	case "darwin":
		return m.readMac(sys)
	default:
		return m.readPC()
	}
}

// ---------- a Mac ----------

func (m *loadMeter) readMac(sys SysInfo) (Load, bool) {
	l := Load{GPU: -1, CPU: -1, Mem: -1, Others: -1}
	procs := parseProcs(runOut(3*time.Second, "/bin/ps", "-Axo", "pid=,ppid=,pcpu=,comm="))
	now, ns := time.Now(), parseGPUTimes(runOut(3*time.Second, "/usr/sbin/ioreg", "-r", "-l", "-w", "0", "-c", "AGXDeviceUserClient"))
	was, at := m.gpuNS, m.gpuAt
	m.gpuNS, m.gpuAt = ns, now
	switch {
	case len(ns) > 0 && was == nil:
		return l, false // the first look
	case len(ns) > 0:
		l.GPU, l.Others = gpuShares(was, ns, now.Sub(at), chimeraPIDs(procs, os.Getpid()))
	default: // a Mac whose driver doesn't say who: how busy it is now
		l.GPU = parseGPUBusy(runOut(3*time.Second, "/usr/sbin/ioreg", "-r", "-d", "1", "-w", "0", "-c", "IOAccelerator"))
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
		if n := strings.ToLower(strings.TrimSuffix(p.name, ".exe")); n == "ollama" || strings.HasPrefix(n, "ollama_") {
			add(p.pid)
		}
	}
	return ours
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

func (m *loadMeter) readPC() (Load, bool) {
	l := Load{GPU: -1, CPU: -1, Mem: -1, Others: -1}
	busy, total, ok := cpuTicks()
	was, wasTotal, polled := m.cpuBusy, m.cpuTotal, m.cpuPolled
	m.cpuBusy, m.cpuTotal, m.cpuPolled = busy, total, ok
	if ok && !polled {
		return l, false // the first look
	}
	if ok && total > wasTotal && busy >= was {
		l.CPU = percent(float64(busy-was), float64(total-wasTotal))
	}
	l.Mem = memInUse()
	if nvidiaAsleep("/sys/bus/pci/devices") {
		l.GPU, l.Others = 0, 0
	} else if g, ok := parseNvidia(runOut(4*time.Second, "nvidia-smi", "--query-gpu=utilization.gpu,memory.used,memory.total,temperature.gpu", "--format=csv,noheader,nounits")); ok {
		l.GPU, l.VRAM, l.Temp = g.GPU, g.VRAM, g.Temp
		if by := parseNvidiaUsers(runOut(5*time.Second, "nvidia-smi", "pmon", "-c", "1", "-s", "u")); by != nil {
			ours := chimeraPIDs(parseProcs(runOut(3*time.Second, "ps", "-eo", "pid=,ppid=,pcpu=,comm=")), os.Getpid())
			rest := 0
			for pid, n := range by {
				if !ours[pid] {
					rest += n
				}
			}
			l.Others = min(rest, 100)
		}
	} else if g, v, ok := amdLinuxLoad("/sys/class/drm"); ok {
		l.GPU, l.VRAM = g, v
	}
	return l, true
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

// amdLinuxLoad reads the amdgpu driver's own count of how busy a card and its memory are.
func amdLinuxLoad(root string) (gpu, vram int, ok bool) {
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
	gpu = -1
	for _, c := range cards {
		if g := num(c); g >= 0 && int(g) > gpu {
			dev := filepath.Dir(c)
			gpu, ok = min(int(g), 100), true
			vram = max(0, percent(num(filepath.Join(dev, "mem_info_vram_used")), num(filepath.Join(dev, "mem_info_vram_total"))))
		}
	}
	return gpu, vram, ok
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
	if h.ownNowLocked(d) {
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
	if d.load == nil || d.load.CPU < 0 || !h.ownNowLocked(d) || h.headAtWorkLocked(d) {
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
