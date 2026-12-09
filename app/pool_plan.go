package main

// chimera pool plan: what a split model's decode would do over a link, from a run that measured it on this
// computer (inferssd-stage's head report: each step's head and tail compute) and a link profile (pool_link.go).
// Each step the head computes, sends the boundary rows (the header, the token and width floats a row, FP32 or
// FP16), the tail computes and answers with the next token: the step costs the head, the rows' time on the
// wire, the delay out, the tail, and the delay back. A recorded trace is replayed from many starting points, so
// what comes out is the spread a real run could meet, not one lucky pass.

import (
	"encoding/json"
	"flag"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// poolRun is the part of an inferssd-stage head report the plan reads.
type poolRun struct {
	Role    string    `json:"role"`
	First   int       `json:"first"`
	Last    int       `json:"last"`
	Width   int       `json:"width"`
	NPrompt int       `json:"n_prompt"`
	HeadMs  []float64 `json:"head_ms"`
	TailMs  []float64 `json:"tail_ms"`
	StepMs  []float64 `json:"step_ms"`
	NetMs   []float64 `json:"net_ms"`
	Prefill float64   `json:"prefill_ms"`
	PreTail float64   `json:"prefill_tail_ms"`
	PreWait float64   `json:"prefill_wait_ms"`
}

// poolPlanResult is one profile's prediction.
type poolPlanResult struct {
	Profile      string  `json:"profile"`
	Note         string  `json:"note"`
	StepMsMedian float64 `json:"step_ms_median"`
	StepMsP95    float64 `json:"step_ms_p95"`
	TokS         float64 `json:"tok_s"`
	LinkMsMedian float64 `json:"link_ms_median"` // what the link adds to a step, median
	LinkMsMean   float64 `json:"link_ms_mean"`
	PrefillLinkS float64 `json:"prefill_link_s"` // the prompt's rows on the wire, one pass
}

const poolHeaderBytes = 24 + 4 // inferssd-stage's header and one token id
const poolReplyBytes = 16

// simulate plays the run's steps over the link from `offset` seconds into its trace; returns each step's time
// and what the link added to it.
func (r *poolRun) simulate(l *poolLink, offset float64, fp16 bool) (steps, link []float64) {
	l.start = time.Unix(0, 0)
	l.offset = offset
	at := l.start
	rowBytes := 4
	if fp16 {
		rowBytes = 2
	}
	bytes := poolHeaderBytes + r.Width*rowBytes
	var lastSend time.Time
	for i := range r.HeadMs {
		head := time.Duration(r.HeadMs[i] * float64(time.Millisecond))
		tail := time.Duration(r.TailMs[i] * float64(time.Millisecond))
		send := at.Add(head)
		start := send
		if l.p.InitWindow > 0 && l.p.IdleMs > 0 && (lastSend.IsZero() || send.Sub(lastSend) > time.Duration(l.p.IdleMs*float64(time.Millisecond))) {
			if rounds := int(math.Floor(math.Log2(float64(bytes)/float64(l.p.InitWindow) + 1))); rounds > 0 {
				start = start.Add(time.Duration(rounds) * 2 * l.oneWay(send))
			}
		}
		lastSend = send
		arrive := start.Add(l.wire(bytes))
		arrive = arrive.Add(l.oneWay(arrive))
		reply := arrive.Add(tail)
		back := reply.Add(l.wire(poolReplyBytes))
		back = back.Add(l.oneWay(back))
		step := back.Sub(at)
		steps = append(steps, step.Seconds()*1000)
		link = append(link, (step-head-tail).Seconds()*1000)
		at = back
	}
	return steps, link
}

func poolQuantile(v []float64, q float64) float64 {
	if len(v) == 0 {
		return 0
	}
	s := append([]float64(nil), v...)
	sort.Float64s(s)
	i := int(math.Min(float64(len(s)-1), math.Floor(q*float64(len(s)))))
	return s[i]
}

func poolMean(v []float64) float64 {
	if len(v) == 0 {
		return 0
	}
	t := 0.0
	for _, x := range v {
		t += x
	}
	return t / float64(len(v))
}

// planRun predicts the run over each profile, replaying a trace from `starts` points spread over it.
func planRun(r *poolRun, profiles map[string]poolProfile, names []string, fp16 bool, starts int, skip int) ([]poolPlanResult, error) {
	if len(r.HeadMs) == 0 || len(r.HeadMs) != len(r.TailMs) {
		return nil, fmt.Errorf("the run has no head and tail times (is it a head's report?)")
	}
	if skip > 0 && skip < len(r.HeadMs) {
		c := *r
		c.HeadMs, c.TailMs = r.HeadMs[skip:], r.TailMs[skip:]
		r = &c
	}
	var out []poolPlanResult
	for _, name := range names {
		p, ok := profiles[name]
		if !ok {
			return nil, fmt.Errorf("no profile %q", name)
		}
		l, err := newPoolLink(p, 0)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		n := 1
		span := 0.0
		if l.trace != nil {
			n = starts
			span = l.trace.dur
		}
		var steps, link []float64
		for k := 0; k < n; k++ {
			s, ln := r.simulate(l, span*float64(k)/float64(n), fp16)
			steps = append(steps, s...)
			link = append(link, ln...)
		}
		rowBytes := 4
		if fp16 {
			rowBytes = 2
		}
		pre := float64(r.NPrompt*(r.Width*rowBytes+4)) * 8 / (p.Mbps * 1e6)
		med := poolQuantile(steps, 0.5)
		out = append(out, poolPlanResult{
			Profile: name, Note: p.Note,
			StepMsMedian: med, StepMsP95: poolQuantile(steps, 0.95), TokS: 1000 / poolMean(steps),
			LinkMsMedian: poolQuantile(link, 0.5), LinkMsMean: poolMean(link), PrefillLinkS: pre,
		})
	}
	return out, nil
}

func runPoolPlanCLI(args []string) int {
	fs := flag.NewFlagSet("chimera pool plan", flag.ContinueOnError)
	runPath := fs.String("run", "", "an inferssd-stage head report (head.json) of a split run")
	profiles := fs.String("profiles", filepath.Join(os.Getenv("HOME"), "Desktop", "ChimeraGPU", "links", "profiles.json"), "link profiles")
	names := fs.String("profile", "all", "profiles to plan for, comma-separated, or all")
	fp16 := fs.Bool("fp16", false, "the rows cross in FP16")
	starts := fs.Int("starts", 24, "points in a recorded trace to replay from")
	skip := fs.Int("skip", 32, "leave out the first steps (a cold cache)")
	asJSON := fs.Bool("json", false, "print JSON")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	b, err := os.ReadFile(*runPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, "pool plan:", err)
		return 1
	}
	var r poolRun
	if err := json.Unmarshal(b, &r); err != nil {
		fmt.Fprintln(os.Stderr, "pool plan:", err)
		return 1
	}
	m, err := loadPoolProfiles(*profiles)
	if err != nil {
		fmt.Fprintln(os.Stderr, "pool plan:", err)
		return 1
	}
	var list []string
	if *names == "all" {
		for k := range m {
			list = append(list, k)
		}
		sort.Strings(list)
	} else {
		list = strings.Split(*names, ",")
	}
	res, err := planRun(&r, m, list, *fp16, *starts, *skip)
	if err != nil {
		fmt.Fprintln(os.Stderr, "pool plan:", err)
		return 1
	}
	if *asJSON {
		b, _ := json.MarshalIndent(res, "", "  ")
		fmt.Println(string(b))
		return 0
	}
	fmt.Printf("split at layer %d, %d floats a row (%s), steps %d after the first %d\n", r.Last, r.Width, map[bool]string{false: "FP32", true: "FP16"}[*fp16], len(r.HeadMs)-*skip, *skip)
	fmt.Printf("%-22s %9s %9s %8s %9s %10s\n", "profile", "step p50", "step p95", "tok/s", "link p50", "prefill s")
	for _, x := range res {
		fmt.Printf("%-22s %9.1f %9.1f %8.2f %9.1f %10.2f\n", x.Profile, x.StepMsMedian, x.StepMsP95, x.TokS, x.LinkMsMedian, x.PrefillLinkS)
	}
	return 0
}
