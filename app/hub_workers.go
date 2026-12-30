package main

// Where a long task's worker steps run. Size says little about this: on Oct 31
// over 203 real steps FX2's gpt-oss:20b took 22 s a step, deepseek-r1:70b, the
// biggest and so always picked, 104 s, and qwen3.5:9b 131 s for less output, at
// a healthy-looking 52 tokens a second, because most of its tokens are hidden
// thinking. So the hub learns what a step really takes on each computer, and a
// step goes where it'll be done soonest, spreading over the task's computers
// unless that costs much. Chats, the combine and a one-step task's only step don't
// come through here: they want the best answer, not the quickest piece. A free
// computer always takes a step in preference to waiting for a busy one, so a slow
// computer still gets work when a round runs steps side by side.

import (
	"fmt"
	"slices"
	"strings"
	"time"
)

const (
	// A step's usual length, for a model that hasn't done one yet, as long as nothing better is known (stepTokensLocked).
	workerStepTokens = 1500
	// Below this size a model is a last resort, behind even one nobody has timed
	// and one that takes a quarter of an hour over a step.
	workerMinParams = 8.0
	workerSmallCost = 10000.0
	// How much a model nobody has timed counts against it: enough that a
	// proven one wins, so leftover test models don't get real work on paper speed.
	workerUnproven  = 600.0
	workerTightCost = 30.0 // close to the memory limit
	// What each step this computer has already done for the task costs it, up
	// to a limit: a similar computer gets the next one, and over a long task a
	// much slower one doesn't keep getting turns.
	workerSpreadCost = 45.0
	workerSpreadMax  = 2
	// What a step that gave nothing usable counts for, on top of its time.
	workerWasted = 300.0
	// How fast the timing follows a model's latest step.
	workerLearnRate = 0.3
)

// workerGuess is the seconds a worker step of that many tokens should take with
// a model that hasn't done one, with what counts against it.
func workerGuess(m ModelInfo, tokens float64) float64 {
	speed := m.Speed()
	if speed <= 0 {
		speed = 15
	}
	secs := tokens / speed
	if m.TokS <= 0 {
		secs += workerUnproven
	}
	return secs + workerLoad(m) + workerExtras(m)
}

func workerLoad(m ModelInfo) float64 { return loadSecs(m) }

func workerExtras(m ModelInfo) float64 {
	extra := 0.0
	if m.ParamsB < workerMinParams {
		extra += workerSmallCost
	}
	if m.Fits == "tight" {
		extra += workerTightCost
	}
	return extra
}

func workerKey(deviceID, model string) string {
	return fmt.Sprintf("%s|%s", deviceID, normModel(model))
}

// workerCostLocked is the seconds st would take with m on d, spread aside: the
// time a worker step has really been taking there, else a guess.
func (h *Hub) workerCostLocked(st *hubStep, d *hubDevice, m ModelInfo) float64 {
	if secs, ok := h.st.WorkerSecs[workerKey(d.ID, m.Name)]; ok {
		return secs + workerLoad(m) + workerExtras(m)
	}
	if st.likely == 0 {
		st.likely = h.stepTokensLocked()
	}
	return workerGuess(m, st.likely)
}

// stepTokensLocked is how many tokens' time a worker step has been taking, with
// what it reads and thinks: of the models that have done some, the middle one's.
// Beside those, a model that never did one looked quick when its step was taken
// for a short one. Since every model is timed by itself (timing.go) that held for
// all of them, and each task was handed to yet another untried one: on Dec 24
// 2026 one of those thought for half an hour about a piece that the computer's
// proven model does in three minutes.
func (h *Hub) stepTokensLocked() float64 {
	var took []float64
	for _, d := range h.st.Devices {
		for _, m := range d.models {
			if secs, ok := h.st.WorkerSecs[workerKey(d.ID, m.Name)]; ok && m.TokS > 0 {
				took = append(took, secs*m.TokS)
			}
		}
	}
	if len(took) == 0 {
		return workerStepTokens
	}
	slices.Sort(took)
	return max(took[len(took)/2], workerStepTokens)
}

// taskStepsOnLocked is how many of st's task's worker steps went to device id.
// workerScoreLocked is what fits ranks a worker step by: higher is better.
func (h *Hub) workerScoreLocked(st *hubStep, d *hubDevice, m ModelInfo) float64 {
	return -slowedBy(h.workerCostLocked(st, d, m), h.elsewhereLocked(d)) - workerSpreadCost*float64(min(h.taskStepsOnLocked(st, d.ID), workerSpreadMax))
}

// partScoreLocked is what fits ranks a part of a pile by (hydra_pile_parts.go): how soon it would be done, as for a worker
// step, but whoever has done one takes the next as readily, since there are many and they're small. All of a pile should
// come out alike, so a computer does it with its small model only when it has no bigger one. What a part took isn't
// learned: a whole step takes many times as long, and the one would be taken for the other.
func (h *Hub) partScoreLocked(st *hubStep, d *hubDevice, m ModelInfo) float64 {
	secs := h.workerCostLocked(st, d, m)
	if m.ParamsB < partSmall*h.largestLocked(st) {
		small := workerUnproven
		if slices.ContainsFunc(d.models, func(o ModelInfo) bool {
			return o.ParamsB > m.ParamsB && o.ForChat() && d.usable(o) && modelOK(o, st) && autoPick(o) && h.workerCostLocked(st, d, o) < 3*secs
		}) {
			small += workerUnproven // a bigger one of the same computer's, though that's small as well, unless it's far slower there
		}
		secs += small
	}
	return -slowedBy(secs, h.elsewhereLocked(d))
}

// partSmall is the share of the network's largest model that one for a pile's part should have.
const partSmall = 0.4

// workerAboutToAskLocked says whether a computer that's free but not asking for
// work this moment would do st much better than d, with score. In a chain that's
// the usual case: the next step arrives as the computer that did the last one
// finishes, just before it asks again. Like a helper step, it gets a moment. A
// computer that's only a little better isn't worth it, and a busy one isn't waited for.
func (h *Hub) workerAboutToAskLocked(st *hubStep, d *hubDevice, score float64) bool {
	if time.Since(st.Created) >= helperWait {
		return false
	}
	for _, o := range h.st.Devices {
		if o == d || h.waiters[o.ID] != nil || st.Exclude[o.ID] || !h.readyLocked(o) {
			continue
		}
		if (st.Target != "" && st.Target != o.ID) || (st.Private && !sameOwner(o.Owner, st.RequesterOwner)) {
			continue
		}
		for _, m := range o.models {
			if m.ForChat() && o.usable(m) && modelOK(m, st) && autoPick(m) && !h.fullLocked(o, m.Name) && h.workerScoreLocked(st, o, m) > score+workerSpreadCost {
				return true
			}
		}
	}
	return false
}

func (h *Hub) taskStepsOnLocked(st *hubStep, id string) int {
	if st.TaskID == "" {
		return 0
	}
	n := 0
	for _, o := range h.steps {
		if o != st && o.TaskID == st.TaskID && o.Assigned == id {
			n++
		}
	}
	return n
}

// noteWorkerStepLocked learns from a finished worker step how long that model
// takes on that computer, loading and thinking included, which is what counts.
// A model that ran out of room or said nothing did it quickly, which mustn't
// read as being quick. A step that was called off says something only when it had
// been going for longer than was to be expected: it takes at least that long.
func (h *Hub) noteWorkerStepLocked(st *hubStep, worker *hubDevice, status string) {
	if st.Prefer != "worker" || st.AssignedAt.IsZero() || st.RunModel == "" {
		return
	}
	secs := st.Finished.Sub(st.AssignedAt).Seconds() - float64(st.Stats.HeldMS)/1000 // not the time it stood still for its person (yours.go)
	switch {
	case status == "cancelled":
		if !slices.ContainsFunc(worker.models, func(m ModelInfo) bool {
			return normModel(m.Name) == normModel(st.RunModel) && secs > h.workerCostLocked(st, worker, m)
		}) {
			return // or the computer doesn't list that model any more, so what was to be expected isn't known
		}
	case st.Stats.DoneReason == "length" || strings.TrimSpace(st.Text.String()) == "":
		secs += workerWasted
	}
	if h.st.WorkerSecs == nil {
		h.st.WorkerSecs = map[string]float64{}
	}
	key := workerKey(worker.ID, st.RunModel)
	if old, ok := h.st.WorkerSecs[key]; ok {
		secs = old + workerLearnRate*(secs-old)
	}
	h.st.WorkerSecs[key] = secs
	h.dirty = true
}
