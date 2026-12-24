package main

import (
	"fmt"
	"math"
	"strings"
)

// How one of the big models would do on this computer (bigmodels.go). InferSSD keeps some of a model in
// memory all the time and as many of its experts as there's room for, and reads the others from the drive
// as they're needed. So what decides is how big a share of the experts fits, and how fast the drive is;
// the rule here gave half to one and a half times the real speed on the twelve computers and models it was
// held against (Dec 2026).

// bigSize is what a model weighs, in decimal GB as its files do.
type bigSize struct {
	Always  float64 // stays in memory all the time
	Experts float64 // read from the drive as they're needed
	Token   float64 // the experts one token uses
	Of, Use int     // experts a layer has, and how many of them a token uses (0: not known, only the share)
}

// Speeds, in tokens a second: from bigFits on it's good for a chat, from bigSlow on for work left running.
const (
	bigFits = 10.0
	bigSlow = 2.0
)

const (
	bigWorkGB   = 2.5 // what InferSSD itself takes beside the model
	bigLeastGB  = 4.5 // and with the few experts it can't do without
	wordsAToken = 0.75
)

// bigFit is how a model would do here.
type bigFit struct {
	State      string  // comfortable, slow, too_big, or unknown while the computer isn't looked at yet
	Tokens     float64 // a second
	Need, Have float64 // memory in GB: what it can't do without, and what it gets here
}

// words is how many words it writes a second.
func (f bigFit) words() float64 { return f.Tokens * wordsAToken }

// bigBudget is the memory a big model gets on this computer, in decimal GB: half of it, so that the rest of
// the computer goes on as before, and on a PC the graphics card's too, less what its screen takes.
func bigBudget(s SysInfo) float64 {
	b := s.RAMGB * gibToGB / 2
	if s.OS == "macOS" {
		return b
	}
	best := 0.0
	for _, g := range s.GPUs {
		best = max(best, g.VRAMGB)
	}
	if best >= 2 { // less is a part of the processor's
		b += max(0, best*gibToGB-1.5)
	}
	return b
}

// bigCapGB is that memory as a computer's is sold and shown: 12 of 24 GB.
func bigCapGB(s SysInfo) int { return int(math.Round(s.RAMGB / 2)) }

// bigDrive is how fast this computer's own drive reads, in GB a second, until InferSSD has measured it.
func bigDrive(s SysInfo) float64 {
	if s.OS != "macOS" {
		return 5
	}
	chip := strings.ToLower(s.Chip)
	for _, better := range []string{"pro", "max", "ultra"} {
		if strings.Contains(chip, better) {
			return 6
		}
	}
	return 3
}

// bigFitOf is how a model of that size would do with budget GB of memory and a drive that reads drive GB a second.
func bigFitOf(m bigSize, budget, drive float64) bigFit {
	f := bigFit{State: "too_big", Need: m.Always + bigLeastGB, Have: budget}
	if budget <= 0 || drive <= 0 || m.Experts <= 0 || m.Token <= 0 {
		f.State = "unknown"
		return f
	}
	cache := budget - m.Always - bigWorkGB
	if cache <= 0 {
		return f
	}
	of, use := m.Of, m.Use
	if of <= 0 || use <= 0 { // only the share is known: the curve hardly depends on more
		use = 8
		of = max(use, int(math.Round(float64(use)*m.Experts/m.Token)))
	}
	hit := expertHits(of, use, cache/m.Experts)
	f.Tokens = 1 / (0.010 + m.Token*(1-hit)/drive + m.Token/60)
	switch {
	case f.Tokens >= bigFits:
		f.State = "comfortable"
	case f.Tokens >= bigSlow:
		f.State = "slow"
	}
	return f
}

// expertHits is the share of the experts a token uses that are in memory already when the most used ones are
// kept there, share of all of them: InferSSD's own curve. A model of that many experts uses a few of them
// far more than the rest, the r-th about 1/r as often as the first, and none more than once a token.
func expertHits(of, use int, share float64) float64 {
	q := max(0, min(1, share)) * float64(of)
	if q >= float64(of) {
		return 1
	}
	tail, most := 0.0, 1/float64(use)
	for r := of; r >= 1; r-- {
		tail += 1 / float64(r)
	}
	at, whole := 0.0, int(q)
	for r := 1; ; r++ {
		step := 1 - at // the last one takes what's left
		if r < of {
			step = min(most, (1-at)/(float64(r)*tail))
		}
		if r > whole {
			return at + (q-float64(whole))*step
		}
		at, tail = at+step, tail-1/float64(r)
	}
}

// bigWindows are the windows a model starts with and can grow to on this computer, and its longest answer, in
// tokens: made for of them (stretch when it reads well past that), with a chat's token taking kv bytes of the memory
// it gets. A chat never takes more than a quarter of that.
func bigWindows(ramGB, budget float64, kv float64, made, stretch int) (start, most, answer int) {
	switch {
	case ramGB >= 60:
		start, answer = 131072, 65536
	case ramGB >= 34:
		start, answer = 65536, 32768
	default:
		start, answer = 32768, 16384
	}
	if kv <= 0 {
		kv = bigKVGuess
	}
	most = 32768
	steps := []int{65536, 131072, 262144}
	if made > 0 && stretch > made {
		steps, made = append(steps, stretch), stretch
	}
	for _, n := range steps {
		if float64(n)*kv <= budget*1e9/4 {
			most = n
		}
	}
	if made > 0 {
		most = min(most, made)
	}
	start = min(start, most)
	return start, most, min(answer, max(start/2, 4096))
}

// bigKVGuess is what a chat's token takes of the memory on a model nobody measured: twice the most of those that were.
const bigKVGuess = 64000.0

// bigWords says how much a model writes here, to go after "writes" or on its own: "about 12 words a second".
func bigWords(tokens float64) string {
	switch n := int(math.Round(tokens * wordsAToken)); {
	case n < 1:
		return "less than a word a second"
	case n == 1:
		return "about a word a second"
	default:
		return fmt.Sprintf("about %d words a second", n)
	}
}

// bigTooBig says why a model that's too big here is.
func bigTooBig(f bigFit) string {
	if f.Have < f.Need {
		return fmt.Sprintf("Too big for this computer: it needs %.0f GB of memory, and %.0f GB is free for it.", math.Ceil(f.Need/gibToGB-0.01), math.Floor(f.Have/gibToGB+0.01))
	}
	return "Too big for this computer: it would write " + bigWords(f.Tokens) + "."
}
