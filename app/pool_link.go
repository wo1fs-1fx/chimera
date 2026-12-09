package main

// chimera pool link: a TCP link emulator for the ChimeraGPU test ground (pool.go). Two stages of a split model
// run on this computer and talk through it, and it holds every byte back as long as the emulated link would:
// the bandwidth each way, then the one-way delay of the moment, either fixed or replayed from a recorded ping
// trace (in the order recorded, so the spikes come as they came: a round trip up to the trace's typical one is
// shared by the two directions, and a stall above it is given whole to the crossing that meets it). Bytes keep their
// order. Optionally a TCP connection's restart after idle is modelled too: after a quiet spell the sender may
// send only an initial window, then twice as much a round trip later, and so on (slow start).

import (
	"bufio"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"math"
	"net"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// poolProfile is one link the emulator can play.
type poolProfile struct {
	Kind     string  `json:"kind"`                // "fixed" or "trace"
	OneWayMs float64 `json:"oneway_ms,omitempty"` // fixed: the delay each way
	Trace    string  `json:"trace,omitempty"`     // trace: the link logger's ping CSV (t,seq,rtt_ms; empty rtt: lost)
	Mbps     float64 `json:"mbps"`                // payload bandwidth each way, megabits a second
	LossMs   float64 `json:"loss_ms,omitempty"`   // trace: the one-way delay a lost ping stands for (default 200)
	// slow start after idle: after IdleMs with nothing sent, a burst may send InitWindow bytes, then double
	// each round trip (0: off)
	IdleMs     float64 `json:"idle_ms,omitempty"`
	InitWindow int     `json:"init_window,omitempty"`
	Note       string  `json:"note,omitempty"`
}

// poolTrace is a recorded link: one-way delays against seconds since the recording began.
type poolTrace struct {
	t   []float64
	ow  []float64
	dur float64
}

func loadPoolTrace(path string, lossMs float64) (*poolTrace, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if lossMs <= 0 {
		lossMs = 200
	}
	tr := &poolTrace{}
	var rtts []float64 // NaN for a lost ping
	sc := bufio.NewScanner(f)
	t0 := math.NaN()
	for sc.Scan() {
		parts := strings.Split(strings.TrimSpace(sc.Text()), ",")
		if len(parts) != 3 {
			continue
		}
		t, err := strconv.ParseFloat(parts[0], 64)
		if err != nil {
			continue // the header
		}
		if math.IsNaN(t0) {
			t0 = t
		}
		rtt := math.NaN()
		if parts[2] != "" {
			v, err := strconv.ParseFloat(parts[2], 64)
			if err != nil {
				continue
			}
			rtt = v
		}
		if n := len(tr.t); n > 0 && t-t0 <= tr.t[n-1] {
			continue // a ping printed late (a timeout line) keeps the order of time
		}
		tr.t = append(tr.t, t-t0)
		rtts = append(rtts, rtt)
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	if len(tr.t) < 2 {
		return nil, fmt.Errorf("%s holds fewer than two pings", path)
	}
	base := typicalRoundTrip(rtts)
	tr.ow = make([]float64, len(rtts))
	for i, rtt := range rtts {
		tr.ow[i] = oneWayOf(rtt, base, lossMs)
	}
	tr.dur = tr.t[len(tr.t)-1] + (tr.t[len(tr.t)-1]-tr.t[0])/float64(len(tr.t)-1)
	return tr, nil
}

// typicalRoundTrip is the median of a trace's answered pings: what a ping takes when nothing holds it up.
func typicalRoundTrip(rtts []float64) float64 {
	var v []float64
	for _, r := range rtts {
		if !math.IsNaN(r) {
			v = append(v, r)
		}
	}
	if len(v) == 0 {
		return 0
	}
	sort.Float64s(v)
	return v[len(v)/2]
}

// oneWayOf is the delay a crossing meets at the moment a ping took rtt, the trace's typical round trip being base.
// Up to base it's ordinary jitter, which the two directions share, so a crossing takes half. Above it is a stall:
// the radio away (the Studio's goes quiet for about 95 ms every 524 ms), and every packet in either direction
// waits until it's back. A ping that met one shows the wait once, in whichever crossing met it, so a crossing at
// that moment waits all of it: rtt - base/2. Charged half each way, the plan was 10% optimistic against two real
// computers (Dec 9 2026: 22.8 ms of link a token planned, 32.6 measured). A lost ping stands for lossMs each way.
func oneWayOf(rtt, base, lossMs float64) float64 {
	if math.IsNaN(rtt) {
		return lossMs
	}
	if rtt <= base {
		return rtt / 2
	}
	return rtt - base/2
}

// oneWay is the delay at `at` seconds into the recording (looped), from the ping sent nearest that moment.
func (tr *poolTrace) oneWay(at float64) float64 {
	x := math.Mod(at, tr.dur)
	i := sort.SearchFloat64s(tr.t, x)
	if i >= len(tr.t) {
		i = len(tr.t) - 1
	} else if i > 0 && x-tr.t[i-1] < tr.t[i]-x {
		i--
	}
	return tr.ow[i]
}

// percentiles of the one-way delays, for the profile's description
func (tr *poolTrace) stats() (p50, p95, p99, max float64) {
	v := append([]float64(nil), tr.ow...)
	sort.Float64s(v)
	q := func(p float64) float64 { return v[int(math.Min(float64(len(v)-1), math.Floor(p*float64(len(v)))))] }
	return q(0.5), q(0.95), q(0.99), v[len(v)-1]
}

func loadPoolProfiles(path string) (map[string]poolProfile, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var m map[string]poolProfile
	if err := json.Unmarshal(b, &m); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return m, nil
}

// poolLink plays one profile.
type poolLink struct {
	p      poolProfile
	trace  *poolTrace
	start  time.Time
	offset float64 // seconds into the recording where this emulation starts
}

func newPoolLink(p poolProfile, offset float64) (*poolLink, error) {
	l := &poolLink{p: p, start: time.Now(), offset: offset}
	if p.Mbps <= 0 {
		return nil, errors.New("a profile needs its bandwidth (mbps)")
	}
	switch p.Kind {
	case "fixed":
	case "trace":
		tr, err := loadPoolTrace(p.Trace, p.LossMs)
		if err != nil {
			return nil, err
		}
		l.trace = tr
	default:
		return nil, fmt.Errorf("a profile's kind is fixed or trace, not %q", p.Kind)
	}
	return l, nil
}

func (l *poolLink) oneWay(at time.Time) time.Duration {
	ms := l.p.OneWayMs
	if l.trace != nil {
		ms = l.trace.oneWay(l.offset + at.Sub(l.start).Seconds())
	}
	return time.Duration(ms * float64(time.Millisecond))
}

func (l *poolLink) wire(n int) time.Duration {
	return time.Duration(float64(n) * 8 / (l.p.Mbps * 1e6) * float64(time.Second))
}

// poolDir is one direction's counters.
type poolDir struct {
	mu        sync.Mutex
	Name      string  `json:"dir"`
	Bytes     int64   `json:"bytes"`
	Chunks    int64   `json:"chunks"`
	Bursts    int64   `json:"bursts"`
	HeldMsSum float64 `json:"held_ms_sum"`
	HeldMsMax float64 `json:"held_ms_max"`
}

// pipe copies src to dst through the link, one direction. It returns when src ends; dst's write side is closed.
func (l *poolLink) pipe(src io.Reader, dst net.Conn, d *poolDir) {
	type chunk struct {
		b   []byte
		due time.Time
	}
	ch := make(chan chunk, 1<<14)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for c := range ch {
			if w := time.Until(c.due); w > 0 {
				time.Sleep(w)
			}
			if _, err := dst.Write(c.b); err != nil {
				for range ch {
				}
				return
			}
		}
	}()
	var txEnd, lastDue, lastArr, burstStart time.Time
	var burstBytes int
	buf := make([]byte, 64<<10)
	for {
		n, err := src.Read(buf)
		if n > 0 {
			now := time.Now()
			b := append([]byte(nil), buf[:n]...)
			// a quiet spell restarts slow start: this chunk opens a new burst
			if l.p.IdleMs > 0 && l.p.InitWindow > 0 && (lastArr.IsZero() || now.Sub(lastArr) > time.Duration(l.p.IdleMs*float64(time.Millisecond))) {
				burstStart, burstBytes = now, 0
				d.mu.Lock()
				d.Bursts++
				d.mu.Unlock()
			}
			lastArr = now
			start := now
			if txEnd.After(start) {
				start = txEnd
			}
			if l.p.InitWindow > 0 && !burstStart.IsZero() {
				// the round of the burst this chunk's last byte falls in waits that many round trips
				burstBytes += n
				round := int(math.Floor(math.Log2(float64(burstBytes)/float64(l.p.InitWindow) + 1)))
				if round > 0 {
					rtt := 2 * l.oneWay(now)
					if earliest := burstStart.Add(time.Duration(round) * rtt); earliest.After(start) {
						start = earliest
					}
				}
			}
			txEnd = start.Add(l.wire(n))
			due := txEnd.Add(l.oneWay(txEnd))
			if due.Before(lastDue) {
				due = lastDue
			}
			lastDue = due
			held := due.Sub(now).Seconds() * 1000
			d.mu.Lock()
			d.Bytes += int64(n)
			d.Chunks++
			d.HeldMsSum += held
			if held > d.HeldMsMax {
				d.HeldMsMax = held
			}
			d.mu.Unlock()
			ch <- chunk{b, due}
		}
		if err != nil {
			close(ch)
			<-done
			if tc, ok := dst.(*net.TCPConn); ok {
				_ = tc.CloseWrite()
			}
			return
		}
	}
}

// relay serves connections on ln, each joined to a new connection to `to` through its own emulated link.
func (l *poolLink) relay(ln net.Listener, to string, logf io.Writer) error {
	for {
		c, err := ln.Accept()
		if err != nil {
			return err
		}
		go func(c net.Conn) {
			defer c.Close()
			// the far stage may still be loading its model: keep trying, as a stage dialling it would
			var u net.Conn
			var err error
			for deadline := time.Now().Add(15 * time.Minute); ; {
				if u, err = net.Dial("tcp", to); err == nil || time.Now().After(deadline) {
					break
				}
				time.Sleep(500 * time.Millisecond)
			}
			if err != nil {
				fmt.Fprintf(os.Stderr, "pool link: cannot reach %s: %v\n", to, err)
				return
			}
			defer u.Close()
			for _, x := range []net.Conn{c, u} {
				if tc, ok := x.(*net.TCPConn); ok {
					_ = tc.SetNoDelay(true)
				}
			}
			out := &poolDir{Name: "to " + to}
			back := &poolDir{Name: "back"}
			var wg sync.WaitGroup
			wg.Add(2)
			go func() { defer wg.Done(); l.pipe(c, u, out) }()
			go func() { defer wg.Done(); l.pipe(u, c, back) }()
			wg.Wait()
			if logf != nil {
				for _, d := range []*poolDir{out, back} {
					b, _ := json.Marshal(d)
					fmt.Fprintln(logf, string(b))
				}
			}
		}(c)
	}
}

func runPoolLinkCLI(args []string) int {
	fs := flag.NewFlagSet("chimera pool link", flag.ContinueOnError)
	listen := fs.String("listen", "127.0.0.1:18300", "where the first stage connects")
	to := fs.String("to", "127.0.0.1:18200", "the second stage's address")
	name := fs.String("profile", "", "the link to play (a name in --profiles)")
	profiles := fs.String("profiles", filepath.Join(os.Getenv("HOME"), "Desktop", "ChimeraGPU", "links", "profiles.json"), "link profiles (chimera pool profiles makes them)")
	offset := fs.Float64("offset", -1, "seconds into a trace to start (default: a random point)")
	logPath := fs.String("log", "", "append each connection's counters here as JSON lines")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	m, err := loadPoolProfiles(*profiles)
	if err != nil {
		fmt.Fprintln(os.Stderr, "pool link:", err)
		return 1
	}
	p, ok := m[*name]
	if !ok {
		fmt.Fprintf(os.Stderr, "pool link: no profile %q in %s\n", *name, *profiles)
		return 1
	}
	off := *offset
	if off < 0 {
		off = float64(time.Now().UnixNano()%3600e9) / 1e9
	}
	l, err := newPoolLink(p, off)
	if err != nil {
		fmt.Fprintln(os.Stderr, "pool link:", err)
		return 1
	}
	ln, err := net.Listen("tcp", *listen)
	if err != nil {
		fmt.Fprintln(os.Stderr, "pool link:", err)
		return 1
	}
	var logf io.Writer
	if *logPath != "" {
		f, err := os.OpenFile(*logPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
		if err != nil {
			fmt.Fprintln(os.Stderr, "pool link:", err)
			return 1
		}
		defer f.Close()
		logf = f
	}
	fmt.Fprintf(os.Stderr, "pool link: %s -> %s through %q (%s, %.0f Mb/s), %.1f s into its trace\n", *listen, *to, *name, p.Kind, p.Mbps, off)
	if err := l.relay(ln, *to, logf); err != nil {
		fmt.Fprintln(os.Stderr, "pool link:", err)
		return 1
	}
	return 0
}

// runPoolProfilesCLI writes the profiles the emulator plays: one per computer the link logger pinged (its
// recorded delays at each bandwidth asked for), plus fixed links for comparison.
func runPoolProfilesCLI(args []string) int {
	fs := flag.NewFlagSet("chimera pool profiles", flag.ContinueOnError)
	dir := fs.String("links", filepath.Join(os.Getenv("HOME"), "Desktop", "ChimeraGPU", "links"), "the link logger's folder (ping-<computer>.csv)")
	out := fs.String("out", "", "where to write them (default <links>/profiles.json)")
	mbpsList := fs.String("mbps", "50,100,200", "bandwidths to pair each recorded trace with, megabits a second")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *out == "" {
		*out = filepath.Join(*dir, "profiles.json")
	}
	var mbps []float64
	for _, s := range strings.Split(*mbpsList, ",") {
		v, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
		if err != nil || v <= 0 {
			fmt.Fprintf(os.Stderr, "pool profiles: bad bandwidth %q\n", s)
			return 2
		}
		mbps = append(mbps, v)
	}
	m := map[string]poolProfile{
		"loopback": {Kind: "fixed", OneWayMs: 0, Mbps: 100000, Note: "no delay: the split's own cost"},
		"tb5-rdma": {Kind: "fixed", OneWayMs: 0.01, Mbps: 50000, Note: "Thunderbolt 5 with RDMA (macOS 26.2): about 10 us each way"},
		"tb-ip":    {Kind: "fixed", OneWayMs: 0.2, Mbps: 20000, Note: "IP over a Thunderbolt bridge"},
		"wired-1g": {Kind: "fixed", OneWayMs: 0.15, Mbps: 940, Note: "both computers on gigabit Ethernet through a switch"},
		"plan-500": {Kind: "fixed", OneWayMs: 1.5, Mbps: 500, Note: "the plan's good Wi-Fi: 3 ms round trip, 500 Mb/s"},
		"plan-100": {Kind: "fixed", OneWayMs: 4, Mbps: 100, Note: "the plan's busy Wi-Fi: 8 ms round trip, 100 Mb/s"},
	}
	files, _ := filepath.Glob(filepath.Join(*dir, "ping-*.csv"))
	for _, f := range files {
		who := strings.TrimSuffix(strings.TrimPrefix(filepath.Base(f), "ping-"), ".csv")
		if who == "router" {
			continue
		}
		tr, err := loadPoolTrace(f, 200)
		if err != nil {
			fmt.Fprintf(os.Stderr, "pool profiles: %s: %v\n", f, err)
			continue
		}
		p50, p95, p99, max := tr.stats()
		for _, v := range mbps {
			note := fmt.Sprintf("the Studio's Wi-Fi to %s as recorded (%.1f h): one-way p50 %.1f, p95 %.1f, p99 %.1f, max %.0f ms; %.0f Mb/s assumed",
				who, tr.dur/3600, p50, p95, p99, max, v)
			name := fmt.Sprintf("%s-wifi-%g", strings.ToLower(who), v)
			m[name] = poolProfile{Kind: "trace", Trace: f, Mbps: v, LossMs: 200, Note: note}
			m[name+"-ss"] = poolProfile{Kind: "trace", Trace: f, Mbps: v, LossMs: 200, IdleMs: 200, InitWindow: 10 * 1448,
				Note: note + "; TCP slow start after 200 ms idle"}
		}
	}
	b, _ := json.MarshalIndent(m, "", "  ")
	if err := os.WriteFile(*out, append(b, '\n'), 0o644); err != nil {
		fmt.Fprintln(os.Stderr, "pool profiles:", err)
		return 1
	}
	names := make([]string, 0, len(m))
	for k := range m {
		names = append(names, k)
	}
	sort.Strings(names)
	for _, k := range names {
		fmt.Printf("%-22s %s\n", k, m[k].Note)
	}
	return 0
}
