package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync/atomic"
	"time"
)

// A page whose script runs without end (a loop that can't stop) answers nothing: it has no facts, no size and no
// picture to give, and whatever it's asked waits until the time is up, with nothing said to be wrong. Such a script is
// stopped where it is, and that place is told: a model that hears only "it froze" can't find the loop.

// stepCallTime is how long one call to Chrome may take: a page that doesn't answer in that runs without end, or its
// Chrome has gone silent. stuckAgain is what it has besides, since a script that only takes long ends. (vars for tests)
var stepCallTime, stuckAgain = 8 * time.Second, 8 * time.Second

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

// holdsUp is that for a page that has let a script of Chimera's take too long. On a busy computer that's often its own slowness: a page that
// answers something small meanwhile has nothing that runs without end, whatever is found at work there (a clock, or Chimera's script
// itself, for which a form was blamed on Dec 30 2026).
func (l *pageLog) holdsUp(ctx context.Context, cc *cdpConn) (where string, stuck bool) {
	if answers(ctx, cc, stuckAgain) || ctx.Err() != nil {
		return "", false
	}
	return l.halt(ctx, cc)
}

// halt stops the script that keeps a page from answering: where says where it was ("" when that can't be told). With no
// script at work there the page is asked once more, and one that answers now was never stuck: twice a page with one small
// drawing on it was called frozen, since Chrome itself had been busy for sixteen seconds (Dec 26 2026). One that still
// doesn't isn't to blame either: its Chrome has gone silent (l.silent, chromeSilent).
func (l *pageLog) halt(ctx context.Context, cc *cdpConn) (where string, stuck bool) {
	c, cancel := context.WithTimeout(ctx, 5*time.Second+roundsTime+stuckAgain)
	defer cancel()
	where, none := l.whatRuns(c, cc)
	if none {
		if answers(c, cc, stuckAgain) {
			return "", false
		}
		l.silent.Store(true)
		chromeSilent()
		return "", true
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
	p, cancel := context.WithTimeout(c, 3*time.Second)
	_, err := cc.call(p, "Debugger.pause", nil)
	cancel()
	switch {
	case err != nil: // a script at work lets this through; not even that is answered
		none = p.Err() != nil && c.Err() == nil
	default:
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

// All Chromes on a Mac share one store of compiled shaders on the drive, behind locks. Some that start side by side can end
// up waiting there for good: Chrome's graphics process stands in it (MTLCompilerFSCache::openSync, open_data_file, flock),
// the page waits for that process with its first picture, and nothing on it answers any more, not even its debugger. It
// happened about once in two hundred starts with many of them at once (Dec 26 2026), and such a page was said to have a
// script that runs without end. A Chrome without that store can't wait there. A page with a 3D scene takes three seconds
// longer to show then, so it's only for the one that takes a silent one's place, and those of the next few minutes.
const chromeSilentFor = 10 * time.Minute

var silentUntil atomic.Int64

// silentWords is said of a page that couldn't be looked at since its Chrome was silent twice.
const silentWords = "the hidden browser gave no sign of life, which isn't the page's doing"

func chromeSilent() { silentUntil.Store(time.Now().Add(chromeSilentFor).Unix()) }

// withoutShaders has a Chrome go without that store while it's needed.
func withoutShaders(cmd *exec.Cmd) {
	if runtime.GOOS != "darwin" || time.Now().Unix() >= silentUntil.Load() {
		return
	}
	if cmd.Env == nil {
		cmd.Env = os.Environ()
	}
	cmd.Env = append(cmd.Env, "MTL_SHADER_CACHE_SIZE=0")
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
