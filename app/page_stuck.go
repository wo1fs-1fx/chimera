package main

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// A page whose script runs without end (a loop that can't stop) answers nothing: it has no facts, no size and no
// picture to give, and whatever it's asked waits until the time is up, with nothing said to be wrong. Such a script is
// stopped where it is, and that place is told: a model that hears only "it froze" can't find the loop.

// stuckAgain is how long a page that didn't answer in stepCallTime has besides: a script that only takes long ends.
const stuckAgain = 8 * time.Second

// watchScripts has Chrome's debugger on for the tab: it stops a script that's running only when it was on before that
// began. A page's own `debugger` line doesn't hold it (debugEvent).
func watchScripts(ctx context.Context, cc *cdpConn) { _, _ = cc.call(ctx, "Debugger.enable", nil) }

// debugEvent takes the debugger's events; true for one of them.
func (l *pageLog) debugEvent(cc *cdpConn, m cdpMsg) bool {
	switch m.Method {
	case "Debugger.scriptParsed":
		var p struct {
			ID    string `json:"scriptId"`
			URL   string `json:"url"`
			Start int    `json:"startLine"`
		}
		if json.Unmarshal(m.Params, &p) == nil && p.URL != "" {
			l.mu.Lock()
			if l.scripts == nil {
				l.scripts = map[string]string{}
			}
			if l.starts == nil {
				l.starts = map[string]int{}
			}
			l.scripts[p.ID], l.starts[p.ID] = p.URL, p.Start
			l.mu.Unlock()
		}
	case "Debugger.paused":
		l.mu.Lock()
		ask := l.pause
		l.pause = nil
		l.mu.Unlock()
		if ask != nil {
			ask <- m.Params
			return true
		}
		go func() { // the page's own `debugger`, with nobody there to go on
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			_, _ = cc.call(ctx, "Debugger.resume", nil)
		}()
	case "Debugger.scriptFailedToParse", "Debugger.resumed", "Debugger.breakpointResolved":
	default:
		return false
	}
	return true
}

// answers says whether a page gives a sign of life in that time.
func answers(ctx context.Context, cc *cdpConn, d time.Duration) bool {
	c, cancel := context.WithTimeout(ctx, d)
	defer cancel()
	_, err := cc.call(c, "Runtime.evaluate", map[string]any{"expression": "1", "returnByValue": true})
	return err == nil || c.Err() == nil || ctx.Err() != nil // what isn't silence isn't this
}

// unstick asks a page for a sign of life. One that gives none, a script that only takes long having had its time, is
// stopped (halt).
func (l *pageLog) unstick(ctx context.Context, cc *cdpConn) (where string, stuck bool) {
	if answers(ctx, cc, stepCallTime) || answers(ctx, cc, stuckAgain) || ctx.Err() != nil {
		return "", false
	}
	return l.halt(ctx, cc)
}

// halt stops the script that keeps a page from answering: where says where it was ("" when that can't be told). With no
// script at work there the page is asked once more, and one that answers now was never stuck: twice a page with one small
// drawing on it was called frozen, since Chrome itself had been busy for sixteen seconds (Dec 26 2026).
func (l *pageLog) halt(ctx context.Context, cc *cdpConn) (where string, stuck bool) {
	c, cancel := context.WithTimeout(ctx, 5*time.Second+roundsTime+stuckAgain)
	defer cancel()
	where, none := l.whatRuns(c, cc)
	if none && answers(c, cc, stuckAgain) {
		return "", false
	}
	// Its scripts are off from now on, or a timer would start the same loop again.
	_, _ = cc.call(c, "Emulation.setScriptExecutionDisabled", map[string]any{"value": true})
	if _, err := cc.call(c, "Debugger.resume", map[string]any{"terminateOnResume": true}); err != nil {
		_, _ = cc.call(c, "Runtime.terminateExecution", nil)
	}
	return where, true
}

// whatRuns halts the script that keeps the page from answering, and says where it is. none: no script is at work there.
func (l *pageLog) whatRuns(c context.Context, cc *cdpConn) (where string, none bool) {
	at := make(chan json.RawMessage, 1)
	l.mu.Lock()
	l.pause = at
	l.mu.Unlock()
	if _, err := cc.call(c, "Debugger.pause", nil); err == nil {
		select {
		case p := <-at:
			if where = l.stackWords(p); where != "" {
				if why := l.roundAndRound(c, cc, framesOf(p)); why != "" {
					where += "; " + why
				}
			}
		case <-time.After(3 * time.Second): // (Chrome itself is busy)
			none = true
		case <-c.Done():
		}
	}
	l.mu.Lock()
	l.pause = nil // (one that comes yet is let go on: debugEvent)
	l.mu.Unlock()
	return where, none
}

// stackWords is a stopped script's place: the function it was in, and those that called it, three at most.
func (l *pageLog) stackWords(params json.RawMessage) string {
	var p struct {
		Frames []struct {
			Name string `json:"functionName"`
			At   struct {
				Script string `json:"scriptId"`
				Line   int    `json:"lineNumber"`
				Column int    `json:"columnNumber"`
			} `json:"location"`
		} `json:"callFrames"`
	}
	if json.Unmarshal(params, &p) != nil {
		return ""
	}
	var out []string
	for _, f := range p.Frames {
		l.mu.Lock()
		u := l.scripts[f.At.Script]
		l.mu.Unlock()
		if u == "" || !strings.HasPrefix(u, l.base) && len(out) == 0 && len(p.Frames) > 1 { // Chimera's own, or a library's: the page's own line that called it says more
			continue
		}
		s := fmt.Sprintf("(%s, line %d, column %d)", l.short(withoutQuery(u)), f.At.Line+1, f.At.Column+1)
		if f.Name != "" {
			s = "`" + capRunes(f.Name, 60) + "` " + s
		}
		if len(out) == 0 || out[len(out)-1] != s {
			out = append(out, s)
		}
		if len(out) == 3 {
			break
		}
	}
	return strings.Join(out, ", called by ")
}
