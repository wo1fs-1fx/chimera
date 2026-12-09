package main

import (
	"fmt"
	"io"
	"math"
	"math/rand"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// an echo server behind the emulator: what comes back took the link both ways
func poolEchoThrough(t *testing.T, p poolProfile) (addr string, stop func()) {
	t.Helper()
	echo, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		for {
			c, err := echo.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) { defer c.Close(); _, _ = io.Copy(c, c) }(c)
		}
	}()
	l, err := newPoolLink(p, 0)
	if err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = l.relay(ln, echo.Addr().String(), nil) }()
	return ln.Addr().String(), func() { ln.Close(); echo.Close() }
}

func poolRoundTrip(t *testing.T, c net.Conn, n int) time.Duration {
	t.Helper()
	b := make([]byte, n)
	start := time.Now()
	if _, err := c.Write(b); err != nil {
		t.Fatal(err)
	}
	if _, err := io.ReadFull(c, b); err != nil {
		t.Fatal(err)
	}
	return time.Since(start)
}

func TestTheLinkHoldsBytesForItsDelayAndBandwidth(t *testing.T) {
	addr, stop := poolEchoThrough(t, poolProfile{Kind: "fixed", OneWayMs: 20, Mbps: 100})
	defer stop()
	c, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	_ = c.(*net.TCPConn).SetNoDelay(true)

	// a byte: the delay out and back, 40 ms
	if rtt := poolRoundTrip(t, c, 1); rtt < 39*time.Millisecond || rtt > 70*time.Millisecond {
		t.Fatalf("a byte's round trip took %v, want about 40 ms", rtt)
	}
	// 250 KB at 100 Mb/s is 20 ms on the wire; the echo sends the first bytes back while the last are still on
	// their way, so out and back overlap: about 20 + 40 ms and the last chunk's 5 ms back, 65 ms
	if rtt := poolRoundTrip(t, c, 250_000); rtt < 60*time.Millisecond || rtt > 120*time.Millisecond {
		t.Fatalf("250 KB's round trip took %v, want about 65 ms", rtt)
	}
}

func TestSlowStartAfterIdleCostsRoundTrips(t *testing.T) {
	// a 1,000-byte window: 4,000 bytes after a quiet spell need two more rounds, so two more round trips
	addr, stop := poolEchoThrough(t, poolProfile{Kind: "fixed", OneWayMs: 15, Mbps: 1000, IdleMs: 50, InitWindow: 1000})
	defer stop()
	c, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	_ = c.(*net.TCPConn).SetNoDelay(true)
	small := poolRoundTrip(t, c, 100) // within the window: the plain round trip
	time.Sleep(120 * time.Millisecond)
	big := poolRoundTrip(t, c, 4000)
	if small > 50*time.Millisecond {
		t.Fatalf("a small write after connecting took %v", small)
	}
	if extra := big - small; extra < 50*time.Millisecond {
		t.Fatalf("4,000 bytes after idle took %v, only %v more than 100 bytes: slow start not applied", big, extra)
	}
}

func TestATraceIsReadAndReplayed(t *testing.T) {
	dir := t.TempDir()
	f := filepath.Join(dir, "ping-FX9.csv")
	// 10 Hz pings: 4 ms, 6 ms, a lost one, 40 ms (an AWDL spike), a timeout line printed late, 8 ms
	csv := "t,seq,rtt_ms\n100.0,0,4\n100.1,1,6\n100.2,2,\n100.3,3,40\n100.25,4,\n100.4,5,8\n"
	if err := os.WriteFile(f, []byte(csv), 0o644); err != nil {
		t.Fatal(err)
	}
	tr, err := loadPoolTrace(f, 200)
	if err != nil {
		t.Fatal(err)
	}
	if len(tr.t) != 5 {
		t.Fatalf("read %d pings, want 5 (the late line dropped)", len(tr.t))
	}
	// the typical round trip is 8 ms (the median of 4, 6, 8 and 40): up to it a crossing takes half, and the 40 ms
	// spike's 32 ms above it is a stall, which the crossing that meets it waits out whole: 40 - 8/2
	for _, c := range []struct{ at, want float64 }{{0, 2}, {0.04, 2}, {0.1, 3}, {0.2, 200}, {0.35, 36}, {0.4, 4}, {0.5 + 0.1, 3}} {
		if got := tr.oneWay(c.at); math.Abs(got-c.want) > 1e-9 {
			t.Errorf("oneWay(%v) = %v, want %v", c.at, got, c.want)
		}
	}
	p50, _, _, max := tr.stats()
	if p50 != 4 || max != 200 {
		t.Errorf("stats p50 %v max %v", p50, max)
	}
}

func TestAStallHoldsUpTheCrossingThatMeetsIt(t *testing.T) {
	// the way a ping becomes a crossing's delay: half up to the typical round trip, the stall above it whole
	for _, c := range []struct{ rtt, want float64 }{{4, 2}, {6, 3}, {96, 93}, {math.NaN(), 200}} {
		if got := oneWayOf(c.rtt, 6, 200); math.Abs(got-c.want) > 1e-9 {
			t.Errorf("oneWayOf(%v) = %v, want %v", c.rtt, got, c.want)
		}
	}
	// pings every 10 ms for 5 minutes over a link that takes 6 ms, but one ping in ten, picked at random, met a
	// stall and took 46 ms
	rng := rand.New(rand.NewSource(1))
	var b strings.Builder
	b.WriteString("t,seq,rtt_ms\n")
	for i := 0; i < 30000; i++ {
		rtt := 6.0
		if rng.Intn(10) == 0 {
			rtt = 46
		}
		fmt.Fprintf(&b, "%.3f,%d,%.3f\n", 1000+float64(i)*0.01, i, rtt)
	}
	f := filepath.Join(t.TempDir(), "ping-FX9.csv")
	if err := os.WriteFile(f, []byte(b.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	// 3,000 tokens over it at a gigabit, each side taking a varying time, so that a token's crossings fall in
	// pings apart from each other's (two crossings within one ping's 10 ms share its delay, as they would a stall)
	n := 3000
	r := &poolRun{Width: 20484, NPrompt: 10, HeadMs: make([]float64, n), TailMs: make([]float64, n)}
	for i := range r.HeadMs {
		r.HeadMs[i], r.TailMs[i] = 20+20*rng.Float64(), 150+100*rng.Float64()
	}
	res, err := planRun(r, map[string]poolProfile{"stalls": {Kind: "trace", Trace: f, Mbps: 1000, LossMs: 200}}, []string{"stalls"}, false, 8, 0)
	if err != nil {
		t.Fatal(err)
	}
	// Each of a token's two crossings meets a stall one time in ten and waits all of its 40 ms then, on top of
	// 3 ms: 2 x (3 + 0.1 x 40) = 14 ms, plus 0.7 ms on the wire. Halving the stall made it 10.7.
	if got := res[0].LinkMsMean; got < 13.5 || got > 16 {
		t.Fatalf("the link added %.1f ms a token on average, want about 14.7", got)
	}
}

func TestThePlanAddsTheLinkToEachStep(t *testing.T) {
	r := &poolRun{Width: 20484, NPrompt: 100, HeadMs: []float64{100, 100}, TailMs: []float64{80, 80}}
	m := map[string]poolProfile{
		"loopback": {Kind: "fixed", OneWayMs: 0, Mbps: 100000},
		"wifi":     {Kind: "fixed", OneWayMs: 4, Mbps: 100},
	}
	res, err := planRun(r, m, []string{"loopback", "wifi"}, false, 4, 0)
	if err != nil {
		t.Fatal(err)
	}
	// wifi: 81,964 bytes at 100 Mb/s is 6.557 ms, 4 ms out, 16 bytes back (0.001 ms), 4 ms back
	wire := float64(poolHeaderBytes+20484*4) * 8 / 100e6 * 1000
	want := 180 + wire + 8 + float64(poolReplyBytes)*8/100e6*1000
	if math.Abs(res[1].StepMsMedian-want) > 0.01 {
		t.Fatalf("wifi step %.3f ms, want %.3f", res[1].StepMsMedian, want)
	}
	if math.Abs(res[0].StepMsMedian-180) > 0.01 {
		t.Fatalf("loopback step %.3f ms, want 180", res[0].StepMsMedian)
	}
	// FP16 halves the rows
	half, _ := planRun(r, m, []string{"wifi"}, true, 4, 0)
	if d := res[1].StepMsMedian - half[0].StepMsMedian; math.Abs(d-wire/2) > 0.1 {
		t.Fatalf("FP16 saved %.3f ms, want about %.3f", d, wire/2)
	}
	// the prompt's rows: 100 rows of 20484 floats and a token, at 100 Mb/s
	if want := float64(100*(20484*4+4)) * 8 / 100e6; math.Abs(res[1].PrefillLinkS-want) > 1e-9 {
		t.Fatalf("prefill link %.4f s, want %.4f", res[1].PrefillLinkS, want)
	}
}
