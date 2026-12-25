package main

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"
)

// A job's time. Two helpers had 27 and 28 entries of a book to check on Dec 24 2026. Both were still at it when their 45
// minutes were up, and nothing of it was kept, though one had written its whole report and was only putting it right. Now
// what there is of an answer by then is handed in, its model hears how long it still has, and one that writes slowly is
// asked for its answer sooner.

var (
	jobTime     = 45 * time.Minute // one job on one computer
	jobLastWord = 6 * time.Minute  // when that's left of a job's time, it's asked for its answer (wordTime)
)

const jobLongAnswer = 10_000 // tokens of a long one

// wordTime is how long before the end of its time a job is asked for its answer: as long as its model takes for a long
// one, a third of all its time at most.
func (h *jobHands) wordTime() time.Duration {
	if h == nil || h.speed <= 0 {
		return jobLastWord
	}
	return max(jobLastWord, min(jobTime/3, time.Duration(jobLongAnswer/h.speed*float64(time.Second))))
}

// timeShort says whether less than so many times that is left.
func (h *jobHands) timeShort(ctx context.Context, times int) bool {
	at, ok := ctx.Deadline()
	return ok && time.Until(at) < time.Duration(times)*h.wordTime()
}

// timeLeft is what a job hears of its time with what its calls gave, once half of it is gone.
func timeLeft(ctx context.Context) string {
	at, ok := ctx.Deadline()
	if left := time.Until(at); ok && left < jobTime/2 {
		return fmt.Sprintf(" This job has %s left, and writing its answer comes out of that: write what you have so far before you look up more.", durWords(max(left.Round(time.Minute), time.Minute)))
	}
	return ""
}

// timeUp is what there is of an answer whose job has run out of its time ("": nothing worth handing in): the parts it wrote on the
// way, and the message its model was writing, up to its last whole line. A section it was writing again and hadn't ended
// stays as it was before. whole: that message had just ended. Half a page or program is none.
func (h *jobHands) timeUp(text, rel string, whole bool) (answer, beside string) {
	text = strings.TrimSpace(text)
	if rel != "" && !jobFileIsText(rel) {
		if b := codeBlocks(text); len(b) == 0 || slices.ContainsFunc(b, func(b codeBlock) bool { return !b.Closed }) {
			return "", ""
		}
		return h.putTogether(text, rel)
	}
	if h == nil {
		if text = withoutFence(text); !whole {
			text = wholeLines(text)
		}
		return enoughWords(text), ""
	}
	if calls, before, _, _ := jobCallsIn(text, h.names); len(calls) > 0 {
		text, whole = before, true
	} else if at := h.brokenCall(text); at >= 0 {
		text, whole = text[:at], true
	}
	last, marked := text, false
	text = ""
	if at := jobPartRe.FindAllStringIndex(last, -1); len(at) > 0 {
		text, last, marked = last, "", true
		if l := at[len(at)-1]; !jobPartEndRe.MatchString(text[l[1]:]) {
			text, last = text[:l[0]], text[l[1]:]
		}
	}
	minded := h.minded
	if !minded && len(h.parts) > 0 { // a section it wrote again takes its old one's place
		h.minded, h.parts = true, piecesOf(joinParts(h.parts))
	}
	if last = h.soFar(withoutFence(last), whole); last != "" && (marked || !jobMuses.MatchString(last) && !jobAnnounces.MatchString(last)) {
		text += "\n<part>\n" + last + "\n</part>"
	}
	answer, beside = h.putTogether(strings.TrimSpace(text), rel)
	h.minded = minded
	return enoughWords(answer), beside
}

// soFar is a stretch of an answer that its model was still writing (whole: it had ended), without a last section that
// had only begun and is there from before.
func (h *jobHands) soFar(text string, whole bool) string {
	p := piecesOf(text)
	if len(p) == 0 || whole {
		return strings.TrimSpace(text)
	}
	last := p[len(p)-1]
	p = p[:len(p)-1]
	if headLevel(last) == 0 || h.oldOne(last) < 0 {
		if last = wholeLines(last); headLevel(last) == 0 || strings.Contains(last, "\n") {
			p = append(p, last)
		}
	}
	return strings.TrimSpace(strings.Join(p, "\n\n"))
}

// enoughWords is an answer that says something, or "".
func enoughWords(s string) string {
	if len(strings.TrimSpace(s)) < jobWordsLeast {
		return ""
	}
	return s
}

// cutWhy is what cut a job's answer (what) off.
func (j *remoteJob) cutWhy(what string) string {
	if j.late {
		return "its time was up (" + durWords(jobTime) + ") before it had ended"
	}
	return what + " was cut off at its length limit"
}
