package main

// A step's words and what it made, on their way to the hub over a line that may be slow or drop (Dec 23 2026). A
// computer sent its words again when the hub's answer got lost, and they stood in the reply twice. Its last words
// were tried once, and a reply without them counted as whole. And a 3D model that took more than half a minute to
// arrive was made again elsewhere, since its computer had said nothing meanwhile.

import (
	"context"
	"errors"
	"time"
	"unicode/utf8"
)

// saidSoFar is how much of a step's words the hub has said it got, in bytes: it goes with the next ones, so that a
// hub which had those already, and whose answer was lost, passes them over. (Older hubs don't look at it.)
type saidSoFar struct {
	Content  int `json:"content"`
	Thinking int `json:"thinking"`
}

// passOver takes off words what the hub has already: it holds has bytes, and they follow the first at.
func passOver(words string, has, at int) string {
	n := has - at
	if n <= 0 {
		return words
	}
	if n >= len(words) {
		return ""
	}
	for n < len(words) && !utf8.RuneStart(words[n]) {
		n++
	}
	return words[n:]
}

var (
	handInTries = 4
	handInPause = 2 * time.Second // before another try, and longer each time
	handInAlive = 5 * time.Second // how often a long one says that it's still coming: the hub gives up on a silent computer after stallAfter
)

// last sends what's left of the step's words before it's said to be done.
func (r *relay) last() {
	for i := range handInTries {
		if i > 0 {
			time.Sleep(time.Duration(i) * handInPause)
		}
		if r.post(); !r.waiting() {
			return
		}
	}
}

// handIn says that a step is done, with the files it made: for as long as they take, and again when it didn't get
// through. A hub that answers has the last word, also when it says no: it may have had the step before.
func (c *HubClient) handIn(id string, stats ChatStats, files []StepFile) (err error) {
	size := 0
	for _, f := range files {
		size += len(f.Data)
	}
	limit := 10*time.Second + time.Duration(size/100_000)*time.Second // a poor line's 100 KB a second
	done := make(chan struct{})
	defer close(done)
	if size > 1<<20 {
		go func() {
			tk := time.NewTicker(handInAlive)
			defer tk.Stop()
			for {
				select {
				case <-done:
					return
				case <-tk.C:
				}
				ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
				_, _ = c.Report(ctx, id, progressReq{})
				cancel()
			}
		}()
	}
	for i := range handInTries {
		if i > 0 {
			time.Sleep(time.Duration(i) * handInPause)
		}
		ctx, cancel := context.WithTimeout(context.Background(), limit)
		_, err = c.call(ctx, "POST", "/v1/steps/"+id+"/complete", completeReq{Stats: stats, Files: files}, nil)
		cancel()
		var ae *apiError
		if err == nil || errors.As(err, &ae) {
			return err
		}
	}
	return err
}
