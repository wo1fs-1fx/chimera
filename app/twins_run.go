package main

// What a script did when Chimera ran it, for Romulus & Remus (twins.go).
//
// A long task's check (judgeRun) says it can't tell whenever an error may not be the script's doing, since a repair
// nobody needed can spoil what works. These two can weigh it. So an error in the script's own code that nothing about
// this computer explains, or its own tests failing, goes back to Romulus, who may say it's meant to; and what the
// script printed goes to Remus, who can't run it himself.
//
// Why: in the first run with a real model (Dec 23 2026, qwen4 on one computer) the script's own checks stopped it,
// Remus found that by hand in three minutes, and a change of Romulus's then broke a case the person had asked for by
// name. Chimera had run the script each time, seen a ValueError, and told nobody.

import (
	"context"
	"fmt"
	"regexp"
	"strings"
)

const (
	ranShows = 2_400 // characters of what a script printed that go to Remus,
	ranEnds  = 900   // and to Romulus, of what came before it stopped
)

// twinRun is what came of running a reply's work.
type twinRun struct {
	ran    bool       // it was run, and nothing went wrong
	faults []twinFind // or this did
	whole  bool       // it ran to its end all the same: what's wrong is in what it shows, or its own tests fail
	what   string     // which is told like this,
	ask    string     // and this is what Romulus is to do about it
	mayBe  bool       // it may be meant to: he can say so, and then it isn't a fault
	shown  string     // what Remus is told of the run
}

// ownTestsRe is how Python's own test runners end when tests fail: unittest on stderr, doctest in what it prints.
var ownTestsRe = regexp.MustCompile(`(?m)^(?:FAILED \((?:\w[\w ]*=\d+(?:, )?)+\)|\*\*\*Test Failed\*\*\* \d+ failures?\.?.*)$`)

// ownTestsFail begins what's said of those.
const ownTestsFail = "its own tests fail"

// ownStop reads a script's run for an error of its own that judgeRun left open: one that ended it in its own code (or
// in Python's library, called with what it was given), and that isn't about this computer, the sandbox or an input
// it wasn't given; or its own tests failing. ok is false when there's none.
func ownStop(kind, runner, goal, script string, res runResult) (c resultCheck, calls []pyFrame, ok bool) {
	if res.Skipped || res.NotRun || res.TooBig || res.TimedOut || res.ExitCode != 0 && res.ExitCode != 1 {
		return c, nil, false
	}
	errs := firstOf(res.Stderr, res.Output)
	c = resultCheck{Outcome: "stopped", Runner: runner, Seconds: res.Seconds}
	e, have := lastPyError(errs)
	if tests := ownTestsRe.FindString(errs + "\n" + res.Output); tests != "" && kind == "run_python" {
		c.Error = ownTestsFail + ": " + strings.TrimSpace(strings.ReplaceAll(tests, "***", ""))
		if f, in := e.scriptFrame(); have && in && !e.Last {
			if envReason(false, e, f, goal, runner, script, false) != "" {
				return c, nil, false
			}
			c.Error, c.Line, c.Source = ownTestsFail+", the last with "+errLine(e), f.Line, capRunes(f.Source, 200)
		}
		return c, nil, true
	}
	f, in := e.scriptFrame()
	if res.ExitCode == 0 || !have || !e.Last || !in || e.Type != "RecursionError" && envReason(kind == "run_blender", e, f, goal, runner, script, false) != "" {
		return c, nil, false
	}
	c.Error, c.Line, c.Source = errLine(e), f.Line, capRunes(f.Source, 200)
	for _, f := range e.Frames { // how it got there, in the script itself
		if f.File == "script.py" {
			calls = append(calls, f)
		}
	}
	return c, calls, true
}

// printed is what a script printed, without its errors.
func printed(res runResult) string {
	out := res.Output
	if errs := strings.TrimSpace(res.Stderr); errs != "" {
		if i := strings.Index(out, errs); i >= 0 {
			out = out[:i] + out[i+len(errs):]
		} else if i := strings.Index(out, "Traceback (most recent call last):"); i >= 0 { // the two came in pieces
			out = out[:i]
		}
	}
	return strings.TrimSpace(out)
}

// outBlock is text in a fence it can't close, its middle left out when it's over most characters.
func outBlock(s string, most int) string {
	if len(s) > most {
		s = strings.ToValidUTF8(s[:most*2/3], "") + "\n…\n" + strings.ToValidUTF8(s[len(s)-most/3:], "")
	}
	f := tickFence(s)
	return f + "\n" + s + "\n" + f
}

func howRun(kind string) string {
	if kind == "run_blender" {
		return "blender -b --factory-startup --python script.py: a fresh scene, no window and no add-ons"
	}
	return "python script.py, with no command-line arguments, no typed input and no network"
}

// stopAsk is what he's to do about a script that stopped on an error of its own.
const stopAsk = "A run stops at the first thing that fails, so find what causes this and put it right, then go through the rest of what the script does and checks, as it would run, and put right what would stop it next. " +
	"What worked must go on working, the cases that were asked for first of all. Keep the rest as it is."

// stopTold is what he's told of it.
func stopTold(kind string, c resultCheck, calls []pyFrame, out string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Chimera ran your script in %s (%s), and ", c.Runner, howRun(kind))
	if c.Line == 0 || strings.HasPrefix(c.Error, ownTestsFail) {
		b.WriteString(c.Error + ".")
		if c.Source != "" {
			fmt.Fprintf(&b, "\nLine %d: %s", c.Line, c.Source)
		}
	} else {
		fmt.Fprintf(&b, "it stopped at line %d:\n    %s\n%s", c.Line, c.Source, c.Error)
		if n := len(calls); n > 1 { // the innermost is the line it stopped at
			b.WriteString("\n\nIt got there from")
			for i := n - 2; i >= max(0, n-5); i-- {
				fmt.Fprintf(&b, "\n- line %d: %s", calls[i].Line, firstOf(calls[i].Source, calls[i].Func))
			}
		}
	}
	if out != "" {
		s := out
		if len(s) > ranEnds {
			s = "…" + strings.ToValidUTF8(s[len(s)-ranEnds:], "")
		}
		b.WriteString("\n\nWhat it had printed by then ends:\n" + outBlock(s, 2*ranEnds))
	}
	return b.String()
}

// told is all Romulus is told of it, before how he's to give his changes.
func (r twinRun) told() string {
	s := r.what + "\n\n"
	if r.ask != "" {
		s += r.ask
		if r.mayBe {
			s += " If the script is right to stop there, change nothing and answer only: NOTHING"
		}
		s += "\n\n"
	}
	return s
}

// scriptRun runs the script a reply holds, for the two (nothing ran: there's none, or it can't be run here).
func (a *App) scriptRun(ctx context.Context, goal, content string, say func(string)) (r twinRun) {
	kind, script, why := pickScript(map[string]bool{"blender": true, "code": true, "general": true}, content)
	if kind == "" || why != "" {
		return r
	}
	runner, blocked := a.scriptBlocker(kind, script)
	if blocked != "" {
		return r
	}
	say("Running the script he wrote in " + runner + " here, sandboxed…")
	res := a.checkScript(ctx, kind, goal, script)
	c := otherBlocks(judgeRun(kind, runner, goal, script, res), content, script)
	own, calls, stopped := ownStop(kind, runner, goal, script, res)
	how := "When Chimera ran the script (" + howRun(kind) + ") "
	switch {
	case c.Outcome == "failed":
		r.what = crashCritique(kind, runner, c)
	case c.Outcome == "wrong_scene":
		r.what, r.whole = sceneCritique(runner, c), true
	case c.Outcome == "skipped":
		return r
	case stopped: // judgeRun couldn't tell, or its tests failed and it ended well all the same (doctest)
		c, r.mayBe, r.whole = own, true, strings.HasPrefix(own.Error, ownTestsFail)
		r.what, r.ask = stopTold(kind, c, calls, printed(res)), stopAsk
		r.shown = how + "it stopped" + map[bool]string{true: fmt.Sprintf(" at line %d", c.Line)}[c.Line > 0] + ": " + sentence(c.Error) + " The one who wrote it says it's right to."
	case c.Outcome == "passed":
		r.ran, r.shown = true, how+"it ran to its end with no error."
	default:
		r.shown = how + "it couldn't be told whether it works: " + strings.TrimPrefix(c.Summary, "Ran the script in "+runner+" here but couldn't tell whether it works: ")
	}
	if r.what != "" {
		f := twinFind{Quote: c.Source, Wrong: firstOf(c.Error, c.Summary)}
		if c.Line > 0 {
			f.Where = fmt.Sprintf("line %d", c.Line)
		}
		r.faults = []twinFind{f}
	}
	if out := printed(res); r.shown != "" && kind == "run_python" && out != "" {
		r.shown += " It printed:\n" + outBlock(out, ranShows) + "\nThat's what the code really does, so don't work those cases out by hand: see whether they came out as they should, and look at what it doesn't try."
	}
	return r
}
