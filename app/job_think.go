package main

// A job that thinks (Dec 21 2026, after a second look at the overnight orchestration test). Every
// review the other computers' models wrote that night was made twice: eight of eight that ran to
// their end at their model's own thinking used up the room they had while still thinking (FX1's
// Qwen4 its 32K window, FX4's Flash Next its 16,384-token answer after half an hour) and came back
// with nothing, and Chimera started each again from nothing with its thinking off. That was 125
// minutes for reviews nobody saw, against 37 for the ones that came back, and the model that had
// handed them out was told nothing of it.
//
// So a job that thinks has room to (jobRoomFor), and its computer gives it a window that holds that
// room (engineRunFor). One that uses it up, or has only thought for jobThinkTime, isn't started
// again: the same model on the same computer is asked once more, with its thinking off, to answer
// from the thinking it had done (jobCarryLine). And a job's line says what became of its earlier
// tries (remoteJob.tale), so the model that handed it over knows where the time went.

import (
	"errors"
	"strings"
	"time"
)

const (
	jobThinkRoom    = 32_768 // more room for a job whose model thinks as much as it does by itself
	jobThinkRoomLow = 8_192  // a little thinking
	jobThinkRoomMax = 65_536 // the deepest levels
	jobCarryRead    = 24_000 // the most of its thinking a job answers from, in tokens
	jobCarryAnswer  = 8_192  // the room kept for that answer
	jobCarryLeast   = 256    // thinking under this many tokens isn't worth answering from
)

// jobThinkTime is how long a job may only think before it's asked to answer from what it has, which
// it has jobTime for: at the 59 tokens a second FX1's Qwen4 writes, 53,000 tokens of thinking; at
// FX4's Flash Next's 9, 8,000 rather than the half hour its first tries took. A variable, for tests.
var jobThinkTime = jobTime / 3

// thinkTime is how long j may only think: a third longer for one that reads something through (code_read.go),
// which is nearly all thinking, and which nobody waits for from the start.
func (j *remoteJob) thinkTime() time.Duration {
	if j.reads != "" {
		return jobThinkTime * 4 / 3
	}
	return jobThinkTime
}

// errJobThought ends a job's request once it has only thought for jobThinkTime.
var errJobThought = errors.New("it had only thought for as long as a job may")

// jobRoomFor is the tokens a job has to think and answer in with model m thinking at think
// (jobThinkFor; "" is m's own setting): jobRoom for its answer, and more for its thinking.
func jobRoomFor(m ModelInfo, think string) int {
	if think == "off" || !m.HasCap("thinking") && len(m.ThinkLevels) == 0 {
		return jobRoom
	}
	switch firstOf(think, m.ThinkDefault) {
	case "off":
		return jobRoom
	case "minimal", "low":
		return jobRoom + jobThinkRoomLow
	case "xhigh", "max":
		return jobRoom + jobThinkRoomMax
	}
	return jobRoom + jobThinkRoom
}

// Why a job's request ended with thinking and no answer (remoteJob.ranOut).
const (
	thoughtRoom = "room" // it filled the room it had
	thoughtTime = "time" // it had only thought for jobThinkTime
	thoughtEnd  = "end"  // it stopped there by itself
)

// ranOutWords is ranOut in words: of the job (its line), or to its model (you). after is how long it may only
// think.
func ranOutWords(ranOut string, after time.Duration, you bool) string {
	switch ranOut {
	case thoughtRoom:
		if you {
			return "your thinking filled the room you had"
		}
		return "its thinking filled the room it had"
	case thoughtTime:
		if you {
			return "you had only thought for " + durWords(after)
		}
		return "it had only thought for " + durWords(after)
	}
	if you {
		return "you stopped after your thinking"
	}
	return "it stopped after its thinking"
}

// jobCarryMark begins the line a job answers from its own thinking by.
const jobCarryMark = "[Chimera: you were already given this job, and your reply to it ended before you had answered"

// jobCarryLine is what a job that used up its thinking is asked with, after the job itself: that
// thinking, its start and as much of its end as read tokens hold (thinkingExcerpt), and to answer.
func jobCarryLine(thinking, ranOut string, after time.Duration, read int) string {
	excerpt := thinkingExcerpt(thinking, max(read, jobCarryLeast))
	fence := tickFence(excerpt)
	return jobCarryMark + ": " + ranOutWords(ranOut, after, true) + ". Your thinking is below. Don't start it over: give your answer now, " +
		"all of it, as the job asks, from what you had worked out.]\n\n" + fence + "\n" + excerpt + "\n" + fence
}

// keepThinking has j answer from the thinking its request had done in the time it took, in place of
// starting it over. It says whether there was enough of it: once a job, and not for a few words.
func (j *remoteJob) keepThinking(thinking, ranOut string, took time.Duration) bool {
	thinking = strings.TrimSpace(thinking)
	if j.thoughts != "" || len(thinking) < jobCarryLeast*3 {
		return false
	}
	j.thoughts, j.ranOut, j.thinkWas = thinking, ranOut, j.thought
	j.tell(ranOutWords(ranOut, j.thinkTime(), false), took)
	return true
}

// level is the thinking its computer was asked for, for its line ("": its model's own setting): what
// it thought at before it answered from that.
func (j *remoteJob) level() string {
	if j.thoughts != "" {
		return j.thinkWas
	}
	return j.thought
}

// tell keeps what became of a request of j's that gave no answer, for its line: why, and how long it
// took.
func (j *remoteJob) tell(why string, took time.Duration) {
	if took >= time.Minute {
		why += " (" + fmtDurShort(took) + ")"
	}
	j.tale = append(j.tale, why)
}

// talk is what a job's line says of its requests that gave no answer, in the order they came, and of
// the thinking it answers from: "" for a job that went straight through.
func (j *remoteJob) talk() string {
	if len(j.tale) == 0 || len(j.tale) == 1 && j.state == "failed" && strings.HasPrefix(j.tale[0], j.why) {
		return "" // the one thing that came of it is why it wasn't done, which its line has said
	}
	s := "; on the way, " + strings.Join(j.tale, ", then ")
	if j.thoughts != "" {
		switch j.state {
		case "running":
			s += "; it's answering from that thinking now"
		case "done":
			s += "; it answered from that thinking"
		}
	}
	return s
}
