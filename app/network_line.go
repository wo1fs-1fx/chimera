package main

import (
	"fmt"
	"math"
	"regexp"
	"slices"
	"strings"
	"time"
)

// What an engine's model is told of the person's computers, with their message: which one it runs on, which others can
// take jobs right now, with which models, how long those take, and what a job there can and can't do. Left to find out,
// models guessed: "can other computers do web search? … Unclear", "this computer is a fourth one (probably FX0 or
// something)", "58 tokens/sec → 4k tokens ≈ 70 minutes?" (Dec 2026). start_jobs with no jobs still lists every model.

const (
	netOnFX     = "[Chimera: you run on %s, the person's own computer, and your tools work there."
	netWords    = 1_400 // tokens of a thousand words
	netPages    = 14_000
	netReadSlow = 45       // a computer that takes that many seconds over ten thousand words is said to
	netHolds    = 64 << 10 // a model with a smaller window is said to hold little: half a book to check took FX0's 45 minutes
	netHoldsFew = ", holds about "
)

// networkLine is that line for a chat with these tools, "" where there are no other computers or no jobs. web: it may
// use the web. A chat that can only ask another model gets their names; mine: only of the person's own computers.
func (a *App) networkLine(kit toolKit, web, mine bool) string {
	if a == nil || a.node == nil || kit.set < toolSetHands {
		return ""
	}
	if !kit.has("start_jobs") {
		if kit.set >= toolSetReach && kit.has("ask_computer") {
			lend := jobLenders(a)
			if mine {
				lend = slices.DeleteFunc(lend, func(d DeviceView) bool { return !sameOwner(d.Owner, a.config().Owner) })
			}
			return whomLine(lend, a.jobPaceOf()) // engine_tools_reach.go
		}
		return ""
	}
	cfg := a.config()
	return networkWords(firstNonEmpty(cfg.DeviceName, "this computer"), cfg.DeviceID, jobLenders(a), a.node.devices(), web && kit.has("web_search"), kit.has("make_assets"), a.jobPaceOf())
}

func networkWords(here, me string, lend, all []DeviceView, web, assets bool, pace *JobPaceStore) string {
	var can []string
	taken := map[string]bool{me: true}
	for _, d := range lend {
		if w := netModelsOf(d, pace); w != "" {
			can = append(can, "\n- "+d.Name+": "+w)
			taken[d.ID] = true
		}
	}
	not := netNotNow(all, taken)
	if len(can)+len(not) == 0 {
		return ""
	}
	s := fmt.Sprintf(netOnFX, here)
	if len(can) == 0 {
		return s + " None of their other computers takes jobs right now: " + strings.Join(not, " and ") + ". So do all of it here.]"
	}
	s += fmt.Sprintf(" %s of their other computers can take jobs from you now (start_jobs), one at a time%s:%s\n",
		map[bool]string{true: "One", false: fmt.Sprint(len(can))}[len(can) == 1], map[bool]string{true: "", false: " each"}[len(can) == 1], strings.Join(can, ""))
	if len(not) > 0 {
		s += "Not now: " + strings.Join(not, ", ") + ".\n"
	}
	does := []string{"see the pictures, pages and PDFs you put in show", "try out a page or a script you put in files"}
	if web {
		does = append([]string{"search the web and read pages by itself (web: true)"}, does...)
	}
	s += "A job's model can " + andList(does) + ", and Chimera saves its answer as a file where you say so (save_as). It knows nothing of this chat or its folder but what you send with the job, and it can't save or change files itself, run Blender or ask the person anything."
	if strings.Contains(strings.Join(can, ""), netHoldsFew) {
		s += " What you send with a job and all it reads for it have to fit in what its model holds, so give one that holds little smaller jobs."
	}
	if assets {
		s += " Pictures and 3D models aren't for jobs: make_assets shares those out by itself."
	}
	return s + "]"
}

// netNotNow says which of the computers take no jobs now, but for those that are taken already.
func netNotNow(all []DeviceView, taken map[string]bool) (not []string) {
	var on, off []string
	for _, d := range all {
		switch {
		case taken[d.ID]:
		case d.Online:
			on = append(on, d.Name)
		case d.LastSeenSec < 7*86400: // one that's gone for good says nothing
			off = append(off, d.Name)
		}
	}
	if len(on) > 0 {
		not = append(not, andList(on)+" (on, but not lending)")
	}
	if len(off) > 0 {
		not = append(not, andList(off)+" (off)")
	}
	return not
}

// eyeRoom is what a model has to hold at a time to look over a few pages: with less it isn't named for that while the
// computer has another that sees.
const eyeRoom = 3*jobPictureTokens + 2*jobRoomLeast

// netModelsOf is a computer's models in a few words: the one that does its jobs, the best one that sees when that one
// doesn't, a bigger one that has to be named, and how many more there are.
func netModelsOf(d DeviceView, pace *JobPaceStore) string {
	pick, ok := jobModelOn(d, pace)
	if !ok {
		return ""
	}
	var eye, named ModelInfo
	eyeRoomy, n := false, 0
	for _, m := range d.Models {
		if !m.ForChat() || m.Remote != "" || m.Fits == "too_big" || !d.OllamaOK && !m.Engine {
			continue
		}
		n++
		if roomy := m.CtxMax <= 0 || m.CtxMax >= eyeRoom; seesFor(d, m) && (eye.Name == "" || roomy && !eyeRoomy || roomy == eyeRoomy && m.ParamsB > eye.ParamsB) {
			eye, eyeRoomy = m, roomy
		}
		if m.ByNameOnly && m.ParamsB > max(pick.ParamsB, named.ParamsB) {
			named = m
		}
	}
	sees := seesFor(d, pick)
	out := []string{fmt.Sprintf("%s does them unless you name another (%s)", pick.Name, netFacts(pick, map[bool]string{true: "sees pictures", false: "doesn't see pictures"}[sees]))}
	n--
	if !sees && eye.Name != "" {
		out = append(out, fmt.Sprintf("%s for what has to be seen (%s)", eye.Name, netFacts(eye, "")))
		n--
	}
	if named.Name != "" {
		out = append(out, fmt.Sprintf("%s only when you name it (%s)", named.Name, netFacts(named, "")))
		n--
	}
	if n > 0 {
		out = append(out, fmt.Sprintf("and %d more", n))
	}
	return strings.Join(out, "; ") + "."
}

// netFacts is what a model is like to give work to: its size, how long it takes, and what else.
func netFacts(m ModelInfo, sees string) string {
	var f []string
	if m.ParamsB > 0 {
		f = append(f, fmt.Sprintf("%.3gB", m.ParamsB))
	}
	if t := firstPositive(m.TokS, m.EstTokS); t > 0 {
		f = append(f, "writes 1,000 words in about "+aboutTime(netWords/t))
	}
	if m.ReadS > 0 {
		if t := netPages / m.ReadS; t >= netReadSlow {
			f = append(f, "reads 10,000 in about "+aboutTime(t))
		}
	}
	if m.CtxMax > 0 && m.CtxMax < netHolds {
		f = append(f, fmt.Sprintf("holds about %s words at a time", fmtNum(max(int(math.Round(float64(m.CtxMax)*0.6/1000)), 1)*1000)))
	}
	if sees != "" {
		f = append(f, sees)
	}
	if m.Missed {
		f = append(f, "poor at finding things in a long text")
	}
	return strings.Join(f, ", ")
}

// aboutTime is some seconds as people say them.
func aboutTime(secs float64) string {
	if secs < 100 {
		return fmt.Sprintf("%.0f s", max(5*math.Round(secs/5), 1))
	}
	return fmtDurShort(time.Duration(secs * float64(time.Second)))
}

func firstPositive(ns ...float64) float64 {
	for _, n := range ns {
		if n > 0 {
			return n
		}
	}
	return 0
}

var netFactsRe = regexp.MustCompile(`\([^()]*\)`)

// netLineOf is the line on the person's other computers that a message goes with: the one it had, when it's answered again.
func (g *GenManager) netLineOf(sess *Session, req chatReq, kept SessionMessage) string {
	switch {
	case req.Regenerate:
		return kept.NetLine
	case req.Offline:
		return ""
	}
	return netLineNow(g.app.networkLine(kitOf(sess.Start), !sess.NoWeb, req.Private), compactedMessages(sess))
}

// netLineNow is the line for a message: none when the chat still sends one that says the same, but for how long things
// take, which changes a little all the time.
func netLineNow(line string, sent []SessionMessage) string {
	for i := len(sent) - 1; i >= 0; i-- {
		if was := sent[i].NetLine; was != "" {
			if netFactsRe.ReplaceAllString(was, "") == netFactsRe.ReplaceAllString(line, "") {
				return ""
			}
			break
		}
	}
	return line
}
