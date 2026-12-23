package main

// A page another computer's model writes for a job is walked through here (page_walk.go) before the lead
// hears of it, and what's wrong with it goes back to its writer, which still has the job and the page at
// hand and changes a few lines (Dec 22 2026, from the overnight orchestration tests).
//
// A helper writes its page from words alone and never sees it run. On Dec 21 the lead then opened each page
// itself, at one size, and passed over most of what was wrong: it was the slowest writer there, with a
// limit on its calls, doing what a measurement and the computer that wrote the page could do between them,
// while that computer sat idle.
//
// Only what's the page's own goes back. A fault the page sent along with the job has too (index.html,
// written by the lead) comes from what the pages share, and the lead is told of it, once. A link to a page
// that isn't there yet, or a picture Chimera is still making, is nobody's fault; and a page whose style
// sheet isn't there yet can't be judged at all.

import (
	"context"
	"fmt"
	"log"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

const (
	mendRounds = 2                // times a page goes back to its writer
	mendTime   = 7 * time.Minute  // the walks and the fixes of one page
	mendRoom   = 6_144            // tokens for one answer: a few edits
	mendAsk    = 12               // faults one request names
	mendWait   = 90 * time.Second // for a walk to begin, behind other pages' walks
)

// walkSlots lets two pages of jobs be walked through at a time: each walk runs up to two Chromes beside the
// engine that's writing here.
var walkSlots = make(chan struct{}, 2)

// walkForJob walks a job's page, with the page it was written after beside it (tests stand in for it).
var walkForJob = func(ctx context.Context, folder string, pages []string, held bool) siteWalk {
	return walkSite(ctx, folder, pages, held, nil)
}

// mendSaid is what the writer is told of its page.
func mendSaid(rel string, faults []walkFault, again bool) string {
	var b strings.Builder
	if again {
		b.WriteString("With those edits made, Chimera opened the page again. This is still wrong with it:\n")
	} else {
		fmt.Fprintf(&b, "Your page is saved as `%s`. Chimera opened it in a browser and used it as a visitor would: scrolled it through, looked at it at %d widths from %d to %d pixels, pressed its buttons, sent its forms and followed its links. This is wrong with it:\n",
			rel, len(walkWidths), walkWidths[len(walkWidths)-1], walkWidths[0])
	}
	for i, f := range faults[:min(len(faults), mendAsk)] {
		fmt.Fprintf(&b, "%d. %s\n", i+1, mendWords(f.Say))
	}
	fmt.Fprintf(&b, "Fix these in `%s` alone: other pages share its style sheet and script, so they stay as they are. Use classes the style sheet has, or put a rule in a <style> block in the page's own head. Leave out what can't be fixed there.\n\n", rel)
	b.WriteString(pageEditAsk)
	return b.String()
}

// mendWords is a fault as a sentence of its own: some are said of the page, some of a part of it.
func mendWords(say string) string {
	for _, own := range []string{"is ", "has ", "asks ", "stops ", "hides "} {
		if strings.HasPrefix(say, own) {
			say = "The page " + say
		}
	}
	return strings.TrimSuffix(upperFirst(say), ".") + "."
}

// mendFaults parts what a walk found on a job's page: what its writer can fix, and what comes from what the
// pages share (the page beside it has it too). soon says whether a file is still being made; why, that the
// page can't be judged yet.
func mendFaults(s siteWalk, rel string, soon func(string) bool) (own, shared []walkFault, why string) {
	for _, f := range s.Faults {
		if f.Page != rel || f.Kind == "alone" || f.Kind == "nav" || f.Kind == "link" && isPageFile(f.To) || f.To != "" && soon(f.To) {
			continue
		}
		if f.Kind == "missing" {
			switch strings.ToLower(path.Ext(f.To)) {
			case ".css", ".js", ".mjs":
				return nil, nil, "`" + f.To + "` isn't there yet"
			}
		}
		if slices.ContainsFunc(s.Faults, func(o walkFault) bool {
			return o.Page != rel && o.Kind == f.Kind && (o.At == f.At || o.Say == f.Say)
		}) {
			shared = append(shared, f)
		} else {
			own = append(own, f)
		}
	}
	return own, shared, ""
}

// soon says whether a file in the chat's folder is still being made: by another job, or by Chimera (make_assets).
func (ej *engineJobs) soon(rel string) bool {
	ej.mu.Lock()
	defer ej.mu.Unlock()
	if slices.ContainsFunc(ej.jobs, func(j *remoteJob) bool { return !j.over() && j.saved == "" && strings.EqualFold(j.SaveAs, rel) }) {
		return true
	}
	return ej.assets.planned(rel)
}

// planned says whether Chimera was asked to make a file at a path of the chat's folder in this reply.
func (ea *engineAssets) planned(rel string) bool {
	if ea == nil {
		return false
	}
	ea.mu.Lock()
	defer ea.mu.Unlock()
	for _, job := range ea.jobs {
		for _, p := range job.paths {
			if strings.EqualFold(p, rel) {
				return true
			}
		}
	}
	return false
}

// mendBeside is the page a job's is walked with, to tell what the pages share from what's its own: the one
// sent along with the job, else the site's front page, else none.
func mendBeside(root, rel, sent string) string {
	for _, p := range []string{sent, path.Join(path.Dir(rel), "index.html"), "index.html"} {
		if p != "" && !strings.EqualFold(p, rel) && isFileAt(filepath.Join(root, filepath.FromSlash(p))) {
			return p
		}
	}
	return ""
}

// faultsWeigh is how much is wrong: what breaks counts for more than what looks wrong.
func faultsWeigh(fs []walkFault) (n int) {
	for _, f := range fs {
		n += map[int]int{1: 5, 2: 2}[f.Rank]
		if f.Rank > 2 {
			n++
		}
	}
	return n
}

// mendLocked has a job's page walked through and fixed by its writer, d, with the words of the job (said: its
// system words, the job, the answer). The job isn't over until that is, and its computer is kept for it.
func (ej *engineJobs) mendLocked(j *remoteJob, d DeviceView, m ModelInfo, said []ChatMessage) {
	ctx, stop := context.WithTimeout(ej.ctx, mendTime)
	j.stop, j.move = stop, nil
	j.state, j.doing, j.mending = "running", nowChecking, true
	ej.busy[d.ID] = true
	go ej.mend(ctx, j, d, m, said)
}

func (ej *engineJobs) mend(ctx context.Context, j *remoteJob, d DeviceView, m ModelInfo, said []ChatMessage) {
	doing := func(what string) {
		ej.mu.Lock()
		j.doing = what
		ej.sayLocked()
		ej.mu.Unlock()
	}
	ej.mu.Lock()
	rel, root, held, model := j.saved, j.root, j.held, j.ran
	beside := mendBeside(root, rel, j.beside)
	j.beside = beside
	ej.mu.Unlock()
	full := filepath.Join(root, filepath.FromSlash(rel))
	pages := []string{rel}
	if beside != "" {
		pages = append(pages, beside)
	}
	t0 := time.Now()
	var first, own, shared []walkFault
	var best []byte // the page with the least wrong with it
	why, fixes := "", 0
	walk := func() (siteWalk, bool) {
		select {
		case walkSlots <- struct{}{}:
			defer func() { <-walkSlots }()
		case <-time.After(mendWait):
			return siteWalk{Why: "other pages were being walked through"}, false
		case <-ctx.Done():
			return siteWalk{Why: "it was stopped"}, false
		}
		s := walkForJob(ctx, root, pages, held)
		return s, s.Why == "" && ctx.Err() == nil
	}
	for round := 0; ; round++ {
		doing(nowChecking)
		s, ok := walk()
		now, err := readInside(root, rel)
		if err != nil || bytesSum(now) != j.sumNow(ej) { // someone else has it now
			why = "it has been changed since it was written"
			break
		}
		if !ok {
			if round == 0 {
				why = firstOf(s.Why, "the time ran out")
			} else { // a fix nobody could look at: the page as it was seen
				j.write(ej, full, now, best)
				fixes--
			}
			break
		}
		found, common, not := mendFaults(s, rel, ej.soon)
		if not != "" {
			why = not
			break
		}
		if round == 0 {
			first, shared = found, common
		} else if faultsWeigh(found) >= faultsWeigh(own) { // no better for it: the page as it was
			j.write(ej, full, now, best)
			fixes--
			break
		}
		own, best = found, now
		if len(own) == 0 || round == mendRounds {
			break
		}
		ask := append(slices.Clone(said), ChatMessage{Role: "user", Content: mendSaid(rel, own, round > 0)})
		words := 0
		for _, c := range ask {
			words += estimateTokens(c.Content)
		}
		if m.CtxMax > 0 && words+mendRoom/2 > m.CtxMax {
			break // no room there to go on
		}
		doing(nowFixing)
		var answer strings.Builder
		final := askRunPrompt(ej.app, ctx, submitReq{Model: model, Target: d.ID, NotHere: true, NoShift: true, Think: firstOf(jobThinkFor(m, "off"), "off"), Messages: ask,
			NeedCtx: words + mendRoom, Purpose: "A page " + ej.engine + "'s job wrote, being fixed: " + j.Name}, func(ev genEvent) {
			switch ev.Type {
			case "delta":
				answer.WriteString(ev.Content)
			case "replay":
				answer.Reset()
				answer.WriteString(ev.Content)
			case "requeued":
				answer.Reset()
			}
		})
		if final.Type != "done" || final.DoneReason == "length" {
			break
		}
		next, did := mendedPage(string(now), answer.String())
		if !did || !j.write(ej, full, now, []byte(next)) {
			break
		}
		fixes++
		ej.mu.Lock()
		j.tokens += final.Tokens
		ej.mu.Unlock()
		said = append(ask, ChatMessage{Role: "assistant", Content: strings.TrimSpace(answer.String())})
	}
	ej.mu.Lock()
	defer ej.mu.Unlock()
	j.stop()
	delete(ej.busy, d.ID)
	j.state, j.mending = "done", false
	j.took = time.Since(j.began)
	j.walked, j.walkWhy = why == "", why
	if j.walked {
		j.mended = 0
		if fixes > 0 {
			j.mended = max(len(first)-len(own), 1)
		}
		for _, f := range own {
			j.left = append(j.left, f.Say)
		}
		for _, f := range shared {
			if ej.sharedTold == nil {
				ej.sharedTold = map[string]bool{}
			}
			if k := f.Kind + "\x00" + f.At; !ej.sharedTold[k] {
				ej.sharedTold[k] = true
				j.shared = append(j.shared, f.Say)
			}
		}
	}
	if j.dropped {
		j.state = "failed"
	}
	log.Printf("jobs: %s, written by %s: %s", rel, d.Name, j.walkLog(first, fixes, time.Since(t0)))
	ej.handOutLocked()
	if !ej.looping && ej.ctx != nil && slices.ContainsFunc(ej.jobs, func(o *remoteJob) bool { return o.state == "waiting" }) {
		ej.looping = true
		go ej.loop(ej.ctx, jobsTick)
	}
	ej.movedLocked()
}

// mendedPage is a page with its writer's edits in it, or the whole page when it wrote that out instead.
func mendedPage(page, answer string) (string, bool) {
	if edits, why := parsePageEdits(answer); why == "" && len(edits) > 0 {
		return editsInto(page, answer)
	}
	if body, _, _, ok := jobFileOf(answer, "page.html"); ok && wholePage(body) && len(body) > len(page)*6/10 {
		return body, true
	}
	return page, false
}

// editsInto is a text with the edits of an answer in it. When some fit and some don't, those that fit go in, since each
// stands for a fault of its own.
func editsInto(text, answer string) (string, bool) {
	edits, why := parsePageEdits(answer)
	if why != "" || len(edits) == 0 {
		return text, false
	}
	if r := editPage(text, edits); r.Applied > 0 && len(r.Misses) == 0 {
		return r.Page, true
	}
	n := 0
	for _, e := range edits {
		if r := editPage(text, []pageEdit{e}); r.Applied > 0 && len(r.Misses) == 0 {
			text, n = r.Page, n+1
		}
	}
	return text, n > 0
}

// sumNow is what the job left at its file.
func (j *remoteJob) sumNow(ej *engineJobs) string {
	ej.mu.Lock()
	defer ej.mu.Unlock()
	return j.sum
}

// write puts a changed page where the job's was, when that's still as the job left it (was), and says whether it did.
func (j *remoteJob) write(ej *engineJobs, full string, was, now []byte) bool {
	dst, err := saveTarget(j.root, j.saved, false)
	if err != nil || full != filepath.Join(j.root, filepath.FromSlash(j.saved)) {
		return false
	}
	if there, err := readReal(dst); err != nil || bytesSum(there) != bytesSum(was) {
		return false
	}
	if writeReal(dst, now, 0o644) != nil {
		return false
	}
	ej.mu.Lock()
	j.sum, j.lines = bytesSum(now), lineCount(now)
	ej.mu.Unlock()
	return true
}

// walkLog is that in a line for the log: what each page's writer had to fix, and what it left.
func (j *remoteJob) walkLog(first []walkFault, fixes int, took time.Duration) string {
	if !j.walked {
		return "not walked through (" + j.walkWhy + ")"
	}
	var was []string
	for _, f := range first {
		was = append(was, f.Kind)
	}
	return fmt.Sprintf("walked through in %s: %d to fix %v, %s, %d left %q, %d shared", durWords(took), len(first), was, countOf(fixes, "round of edits", "rounds of edits"), len(j.left), j.left, len(j.shared))
}

// walkWords is what the walk through a job's page came to, for whoever reads the job's results.
func (j *remoteJob) walkWords() string {
	if !j.walked {
		if j.walkWhy != "" {
			return "\n  Chimera couldn't walk through it (" + j.walkWhy + "): check_site can."
		}
		return ""
	}
	var b strings.Builder
	switch {
	case j.mended > 0 && len(j.left) == 0:
		fmt.Fprintf(&b, "\n  Chimera walked through it as check_site does, and %s fixed what was wrong with it (%s). Nothing is left that can be measured.", j.device, countOf(j.mended, "thing", "things"))
	case len(j.left) == 0:
		b.WriteString("\n  Chimera walked through it as check_site does: nothing wrong that can be measured.")
	default:
		b.WriteString("\n  Chimera walked through it as check_site does")
		if j.mended > 0 {
			fmt.Fprintf(&b, ", and %s fixed %s", j.device, countOf(j.mended, "thing", "things"))
		}
		b.WriteString(". Still wrong with it, yours to fix:")
		for _, s := range j.left[:min(len(j.left), 6)] {
			b.WriteString("\n  - " + s)
		}
		if n := len(j.left) - 6; n > 0 {
			fmt.Fprintf(&b, "\n  - …and %d more: check_site lists them", n)
		}
	}
	if len(j.shared) > 0 {
		fmt.Fprintf(&b, "\n  On `%s` too, so it's in what the pages share (the style sheet or the script), where one change fixes them all:", j.beside)
		for _, s := range j.shared[:min(len(j.shared), 6)] {
			b.WriteString("\n  - " + s)
		}
	}
	return b.String()
}
