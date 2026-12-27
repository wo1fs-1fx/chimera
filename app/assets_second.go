package main

// A game's picture or 3D shape that takes far too long where it is gets made by a second computer too, one with
// nothing else to do, and the first of the two that's done counts (Dec 22 2026: FX2, short of memory, was at a
// lantern for a quarter of an hour, with a whole reply waiting for it, while FX4 sat idle after making a key in
// 27 seconds). A character's rig is made on this computer alone, and looks and checks are quick: those stay as
// they are.

import (
	"slices"
	"strings"
	"time"
)

// How long a step may take before an idle computer makes the same thing: twice what one like it took that
// computer this time, and a while more; or, when it hasn't made one yet, secondUnknown. Variables, for tests.
var (
	secondMore    = 45 * time.Second
	secondUnknown = 4 * time.Minute
	secondPainted = 10 * time.Minute // a shape at a 3D Head that paints well, for a computer whose Head doesn't
)

// secondLocked is a step for m, which has nothing of its own to do: one another computer has been at for too
// long. nil when there's none, and then m looks again as soon as there may be.
func (r *assetRun) secondLocked(m assetMaker) *assetStep {
	if r.taken != nil && r.taken(m) {
		return nil // it would only wait for its graphics card
	}
	var slow *assetStep
	soonest := time.Duration(-1)
	for _, s := range r.going {
		if s.twin != nil || s.lane == m.lane() || makerWords[s.kind] == "" || !s.canRun(m, r) {
			continue
		}
		wait := secondUnknown
		if d, ok := r.took[m.lane()+" "+s.kind]; ok {
			wait = 2*d + secondMore
		}
		if s.own && !(s.kind == "mesh" && m.Paints || s.kind == "surface" && m.Surface != "") {
			wait = max(wait, secondPainted)
		}
		if left := wait - time.Since(s.began); left > 0 {
			if soonest < 0 || left < soonest {
				soonest = left
			}
		} else if slow == nil || s.began.Before(slow.began) {
			slow = s
		}
	}
	if slow == nil {
		if soonest >= 0 {
			r.wakeInLocked(soonest)
		}
		return nil
	}
	slow.twin = &assetStep{job: slow.job, kind: slow.kind, avoid: slow.avoid, plain: slow.plain, twin: slow}
	return slow.twin
}

// wakeInLocked has every lane look again at what it can take in d, unless it will sooner.
func (r *assetRun) wakeInLocked(d time.Duration) {
	now := time.Now()
	if r.wakeAt.After(now) && !now.Add(d).Before(r.wakeAt) {
		return
	}
	r.wakeAt = now.Add(d)
	time.AfterFunc(d, r.wake)
}

// twinGoesOnLocked says whether the same step is still being done on another computer.
func (r *assetRun) twinGoesOnLocked(s *assetStep) bool {
	return s.twin != nil && slices.Contains(r.going, s.twin)
}

// placesLocked keeps what's being done to j now, and where: on two computers at once, when the first took
// too long.
func (r *assetRun) placesLocked(j *assetJob) {
	var at []string
	j.stepNow = ""
	for _, s := range r.going {
		if s.job == j && !s.beaten {
			j.stepNow, at = s.kind, append(at, s.place)
		}
	}
	j.onNow = strings.Join(at, " and ")
}
