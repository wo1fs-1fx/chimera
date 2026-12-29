package main

// What a job really takes on each of the person's other computers (Dec 21 2026, after the
// overnight orchestration test: Qwen3.8 Flash Next on FX3 handing jobs to the others' Qwen4s).
// FX2's Qwen4 listed 52 tokens a second and wrote 4.7 for jobs that night (its window was
// likely too big for its memory), so a critic there ran into the 45-minute job limit, and
// Chimera went on giving it jobs by what it listed. As a long task's worker steps have the hub
// learn the seconds a step takes per computer and model (worker_secs, hub_workers.go), the
// computer that hands jobs out learns, per computer and model, how long a job took there all
// in (handed over to answered: the queue there, loading, reading the job, thinking, writing)
// and how fast it wrote. Jobs go where they'll be done soonest by that (engineJobs.handOutLocked),
// and a computer and model that wrote at a quarter or less of the speed it lists, or couldn't
// do a job in its time at half of it, gets no job that doesn't name it for jobSlowFor, nor one that
// does for jobSlowNamed, unless nothing else could do it (one that does: unless nothing else is free). A job it's writing that slowly goes to another
// computer on the way (engineJobs.watchPace), as does one it hasn't begun to write long after it
// should have (watchSilence). Kept in job-pace.json in the data folder.

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"
)

const (
	jobPaceRate   = 0.3                 // how fast what's learned follows the latest job (worker_secs' rate)
	jobPaceTokens = 3000.0              // a job's length in tokens, thinking included, for a model no job has timed,
	jobPaceReads  = 2000.0              // and what it has to read first
	jobUnproven   = 300.0               // seconds held against a computer and model no job has timed yet
	jobWasted     = 300.0               // and against one whose job came back with nothing
	jobSlowShare  = 0.25                // writing at this share of the speed it lists, or less, is far too slow
	jobSlowFor    = 12 * time.Hour      // how long that keeps it out of jobs that don't name it
	jobSlowNamed  = 3 * time.Hour       // and out of those that do, while another could do them
	jobPaceKeep   = 30 * 24 * time.Hour // what's learned of one no job has gone to since is let go
	jobPaceMost   = 200                 // computers and models kept
)

// jobSlowLook is how long a job has been writing before its speed is judged on the way, and how
// often after that (a quarter of it). A variable, for tests.
var jobSlowLook = 2 * time.Minute

// jobPace is what's been learned of jobs on one computer with one model.
type jobPace struct {
	Device string  `json:"device"` // the computer's name, as last seen
	Model  string  `json:"model"`
	Jobs   int     `json:"jobs"`            // jobs timed there
	Secs   float64 `json:"secs,omitempty"`  // a job's seconds there, all in
	TokS   float64 `json:"tok_s,omitempty"` // how fast it wrote, thinking included
	// What its computer listed for it when it was last timed: its speed and window. A change in
	// either means something changed there, so it's given jobs again (held).
	Listed float64 `json:"listed,omitempty"`
	Window int     `json:"window,omitempty"`
	// Slow: when it wrote far slower than it lists (at SlowTokS), or ran out of time (SlowTokS 0).
	Slow     time.Time `json:"slow,omitempty"`
	SlowTokS float64   `json:"slow_tok_s,omitempty"`
	At       time.Time `json:"at"`
}

// JobPaceStore keeps what's been learned, by workerKey (computer id and model).
type JobPaceStore struct {
	path string
	mu   sync.Mutex
	m    map[string]jobPace
}

func NewJobPaceStore(dataDir string) *JobPaceStore {
	p := &JobPaceStore{path: filepath.Join(dataDir, "job-pace.json"), m: map[string]jobPace{}}
	if b, err := os.ReadFile(p.path); err == nil {
		_ = json.Unmarshal(b, &p.m)
	}
	return p
}

// saveLocked writes what's kept, the oldest let go past jobPaceMost.
func (p *JobPaceStore) saveLocked() {
	for k, r := range p.m {
		if time.Since(r.At) > jobPaceKeep {
			delete(p.m, k)
		}
	}
	if len(p.m) > jobPaceMost {
		keys := make([]string, 0, len(p.m))
		for k := range p.m {
			keys = append(keys, k)
		}
		sort.Slice(keys, func(i, j int) bool { return p.m[keys[i]].At.After(p.m[keys[j]].At) })
		for _, k := range keys[jobPaceMost:] {
			delete(p.m, k)
		}
	}
	if b, err := json.MarshalIndent(p.m, "", "  "); err == nil {
		_ = writeFileAtomic(p.path, b)
	}
}

// get is what's been learned of a computer's model.
func (p *JobPaceStore) get(id, model string) (jobPace, bool) {
	if p == nil {
		return jobPace{}, false
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	r, ok := p.m[workerKey(id, model)]
	return r, ok
}

// recordLocked is the record for d's model m, made ready for what was just seen.
func (p *JobPaceStore) recordLocked(d DeviceView, m ModelInfo) (string, jobPace) {
	key := workerKey(d.ID, m.Name)
	r := p.m[key]
	r.Device, r.Model, r.At = d.Name, m.Name, time.Now()
	r.Listed, r.Window = m.Speed(), m.CtxMax
	return key, r
}

// soloPace is how fast a job is written while its computer's engine writes nothing else (engine_places.go). Beside others its
// speed says nothing of its computer, least of all while the engine reads a long text for one of them: a token comes every few
// seconds then.
type soloPace struct {
	at   time.Time // when the newest of its words came, zero when the engine was at others as well
	secs float64
	size int // characters
}

// came is told of words of the job that have just come, as its engine writes so many replies at once.
func (p *soloPace) came(at time.Time, size, replies int) {
	if replies > 1 {
		p.at = time.Time{}
		return
	}
	if !p.at.IsZero() {
		p.secs += at.Sub(p.at).Seconds()
		p.size += size
	}
	p.at = at
}

// tokS is the tokens a second that makes, 0 when there was too little of it to tell.
func (p *soloPace) tokS() float64 {
	if p.secs < jobSlowLook.Seconds() {
		return 0
	}
	return float64(p.size) / 3 / p.secs
}

// learn folds a job that came back into what's known of d's model m: its seconds all in, and how
// fast it wrote (0: not known). One that answered with nothing counts jobWasted longer, as the
// hub's worker steps count one (noteWorkerStepLocked). One that wrote far slower than m lists is
// held out (slowNow).
func (p *JobPaceStore) learn(d DeviceView, m ModelInfo, secs, tokS float64, wasted bool) {
	if p == nil || m.Name == "" {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	key, r := p.recordLocked(d, m)
	if wasted {
		secs += jobWasted
	}
	if r.Jobs == 0 || r.Secs <= 0 {
		r.Secs = secs
	} else {
		r.Secs += jobPaceRate * (secs - r.Secs)
	}
	if tokS > 0 {
		if r.TokS <= 0 {
			r.TokS = tokS
		} else {
			r.TokS += jobPaceRate * (tokS - r.TokS)
		}
	}
	r.Secs, r.TokS = round1(r.Secs), round2(r.TokS)
	r.Jobs++
	switch {
	case tokS > 0 && tooSlow(tokS, r.Listed):
		r.Slow, r.SlowTokS = time.Now(), round2(tokS)
	case tokS > 0 && !r.Slow.IsZero() && r.SlowTokS > 0:
		r.Slow, r.SlowTokS = time.Time{}, 0 // it writes as it lists again
	}
	p.m[key] = r
	p.saveLocked()
}

// usualSecs is what a job that took secs and wrote tokens at tokS would have taken had it been of the usual
// length: a long one, a critic's or a reader's, says no more of its computer than a short one does.
func usualSecs(secs, tokens, tokS float64) float64 {
	if tokS <= 0 || tokens <= jobPaceTokens {
		return secs
	}
	return max(secs-(tokens-jobPaceTokens)/tokS, jobPaceTokens/tokS)
}

// speed is how fast d's model m writes, as measured on jobs there, else as its computer lists it (0: not known).
func (p *JobPaceStore) speed(d DeviceView, m ModelInfo) float64 {
	if r, ok := p.get(d.ID, m.Name); ok && r.TokS > 0 {
		return r.TokS
	}
	return m.Speed()
}

// markSlow holds d's model m out of jobs that don't name it: it's writing at tokS, far slower than
// it lists, or (tokS 0) it couldn't do a job in its time.
func (p *JobPaceStore) markSlow(d DeviceView, m ModelInfo, tokS float64) {
	if p == nil || m.Name == "" {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	key, r := p.recordLocked(d, m)
	r.Slow, r.SlowTokS = time.Now(), round2(tokS)
	if tokS > 0 && r.TokS <= 0 {
		r.TokS = round2(tokS)
	}
	p.m[key] = r
	p.saveLocked()
}

// tooSlow says whether writing at tokS is far slower than listed (unknown: never).
func tooSlow(tokS, listed float64) bool { return listed > 0 && tokS < listed*jobSlowShare }

// slowNow says whether d's model m is held out of jobs that don't name it, and what's known of it:
// it was found far too slow within jobSlowFor, and what its computer lists for it hasn't changed
// since (a change means the person changed something there, and it's given jobs to find out).
func (p *JobPaceStore) slowNow(d DeviceView, m ModelInfo) (jobPace, bool) {
	r, ok := p.get(d.ID, m.Name)
	if !ok || r.Slow.IsZero() || time.Since(r.Slow) > jobSlowFor {
		return r, false
	}
	if r.Window != m.CtxMax || r.Listed > 0 && (m.Speed() > r.Listed*1.5 || m.Speed() < r.Listed/1.5) {
		return r, false
	}
	return r, true
}

// cost is the seconds a job would take with d's model m, as far as Chimera knows: the time jobs
// took there, else a guess from how fast it writes (measured on the way, or as it lists) with
// jobUnproven held against it, so a proven quick one goes first; loading it when it isn't loaded,
// and hydra's worker extras (a small model, or one close to its memory's limit).
func (p *JobPaceStore) cost(d DeviceView, m ModelInfo) float64 {
	r, ok := p.get(d.ID, m.Name)
	if ok && r.Jobs > 0 && r.Secs > 0 {
		return r.Secs + loadSecs(m) + workerExtras(m)
	}
	speed := m.Speed()
	if ok && r.TokS > 0 {
		speed = r.TokS
	}
	if speed <= 0 {
		speed = 15
	}
	secs := jobPaceTokens/speed + loadSecs(m) + jobUnproven + workerExtras(m)
	if m.ReadS > 0 {
		secs += jobPaceReads / m.ReadS
	}
	return secs
}

// slowWords is what kept d's model m out of jobs, or "".
func (p *JobPaceStore) slowWords(d DeviceView, m ModelInfo) string {
	r, slow := p.slowNow(d, m)
	switch {
	case !slow:
		return ""
	case r.SlowTokS > 0:
		return fmt.Sprintf("a job here wrote %.1f tokens a second, against the %.0f it lists", r.SlowTokS, r.Listed)
	}
	return "a job here ran out of its " + fmtDurShort(jobTime)
}

// words is what start_jobs tells a model of a computer's model from what jobs did there, or "".
func (p *JobPaceStore) words(d DeviceView, m ModelInfo) string {
	if r, slow := p.slowNow(d, m); slow {
		return p.slowWords(d, m) + ", so jobs go to other computers until " + r.Slow.Add(jobSlowFor).Format("15:04")
	}
	r, ok := p.get(d.ID, m.Name)
	if !ok || r.Jobs == 0 {
		return ""
	}
	s := fmt.Sprintf("jobs here took about %s", fmtDurShort(time.Duration(r.Secs*float64(time.Second))))
	if r.TokS > 0 {
		s += fmt.Sprintf(", writing %.1f tokens a second", r.TokS)
	}
	return s
}
