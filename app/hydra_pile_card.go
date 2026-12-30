package main

// The card of a long task that's a pile (hydra_pile.go): who is at which part, what went back, how many things are done.
// It's one of the two places where a pile shows (pileSeen); the other is a run of Hydra's (hydra_alike.go). Nothing here
// says how a pile is done. When the old long tasks go, this file goes with them.

import (
	"context"
	"fmt"
	"strings"
	"time"
)

// pileCard shows a pile on the card of its long task.
type pileCard struct{ *pileRun }

// runPile does the task as a pile, to its end.
func (t *TaskManager) runPile(ctx context.Context, run *taskRun, req taskReq, p *pile) {
	r := t.newPileRun(run.id, req, p, nil)
	r.run = run
	c := pileCard{r}
	c.begins()
	switch end := r.does(ctx); {
	case end.stopped:
		c.ends("cancelled", end.text, strings.TrimSpace(end.note+" "+c.toRead()))
	case end.text == "":
		run.mu.Lock()
		why := firstFailure(run.rec.Steps)
		run.mu.Unlock()
		t.fail(run, strings.TrimSpace(end.note+" "+why))
	default:
		c.ends("done", end.text, strings.TrimSpace(end.note+" "+c.toRead()))
	}
}

// begins has the card show the parts.
func (c pileCard) begins() {
	p := c.p
	plan := hydraPlan{Title: p.title, Kind: "general", Summary: p.summary(len(c.parts), c.places())}
	if p.form == pileCode {
		plan.Kind = "code"
	}
	for k, part := range c.parts {
		plan.Steps = append(plan.Steps, hydraStep{ID: fmt.Sprintf("s%d", k+1), Title: p.partTitle(part.all), Kind: plan.Kind, Status: "waiting", Things: len(part.all)})
	}
	c.run.mu.Lock()
	c.run.rec.hydraPlan, c.run.rec.Phase, c.run.rec.Round, c.run.rec.Rounds = plan, "working", 1, 1 // the check of its parts takes the place of a review
	c.run.rec.Pile = &TaskPile{One: p.one, Many: p.many, Count: len(p.things), Made: p.made}
	c.run.mu.Unlock()
	c.run.push(true)
	c.saves()
}

// ends puts the result in the reply.
func (c pileCard) ends(phase, text, note string) {
	c.t.showResult(c.run, text)
	c.run.mu.Lock()
	c.run.saved, c.run.rec.Phase, c.run.rec.Note = text, phase, note
	for i := range c.run.rec.Pile.Back {
		c.run.rec.Pile.Back[i].Open = false
	}
	for i := range c.run.rec.Steps {
		if s := &c.run.rec.Steps[i]; s.Status == "waiting" || s.Status == "running" { // it was stopped
			s.Status, s.Error, s.Also = "failed", "cancelled", ""
		}
	}
	c.run.mu.Unlock()
	c.run.push(true)
	c.saves()
}

func (c pileCard) saves() { c.t.save(c.run, false) }

func (c pileCard) asks(g *pileGo, _ []ChatMessage) {
	if g.part != nil {
		return
	}
	c.run.mu.Lock()
	c.run.rec.Phase = "combining"
	c.run.mu.Unlock()
	c.run.push(true)
}

func (c pileCard) hears(g *pileGo, ev genEvent) {
	switch {
	case g.part == nil && ev.Type == "assigned":
		c.run.mu.Lock()
		c.run.rec.SynthDevice, c.run.rec.SynthOwner, c.run.rec.SynthModel = deviceLabelGo(ev), ev.Owner, ev.Model
		c.run.mu.Unlock()
		c.run.push(true)
	case g.part == nil && (ev.Type == "done" || ev.Type == "error" || ev.Type == "cancelled"):
		c.run.mu.Lock()
		c.run.rec.Tokens += ev.Tokens
		c.run.rec.Credits += ev.Credits
		c.run.mu.Unlock()
	case g.part == nil:
	case ev.Type == "assigned" || ev.Type == "queued" || ev.Type == "requeued":
		c.show(g.part)
	case ev.Type == "note":
		c.step(g.part, func(s *hydraStep) { s.Note = ev.Reason })
	case ev.Type == "done":
		c.took(g, ev)
	}
}

// took counts what an answer took.
func (c pileCard) took(g *pileGo, ev genEvent) {
	c.mu.Lock()
	shut := c.shut || g.part.over
	c.mu.Unlock()
	if shut {
		return
	}
	c.run.mu.Lock()
	defer c.run.mu.Unlock()
	s := &c.run.rec.Steps[g.part.step]
	s.Tokens, s.Credits, s.Free = s.Tokens+ev.Tokens, s.Credits+ev.Credits, ev.Free
	if ev.TokPerSec > 0 {
		s.TokS = ev.TokPerSec
	}
	c.run.rec.Tokens += ev.Tokens
	c.run.rec.Credits += ev.Credits
}

// went takes in what a go came to. What's there of the result goes along, for the chat file.
func (c pileCard) went(g *pileGo, _ map[int]pileAnswer, why string) func() {
	part := g.part
	c.run.mu.Lock()
	defer c.run.mu.Unlock()
	c.run.rec.Pile.Done = len(c.got)
	if !part.over {
		return func() { c.show(part) }
	}
	s := &c.run.rec.Steps[part.step]
	s.Status, s.Output, s.Finished, s.Also, s.AlsoModel, s.Error = "done", c.partTextLocked(part), time.Now(), "", "", ""
	s.Device, s.Owner, s.Model, s.Local = g.name, g.owner, g.model, g.local
	if len(part.left) > 0 {
		s.Status, s.Error = "failed", why
	}
	c.run.saved = c.p.join(c.got) // what's there if Chimera closes now
	return func() { c.run.push(true) }
}

// partTextLocked is a part's answers, for whoever opens its light on the card.
func (c pileCard) partTextLocked(part *pilePart) string {
	mine := map[int]pileAnswer{}
	for _, i := range part.all {
		if a, ok := c.got[i]; ok {
			mine[i] = a
		}
	}
	return c.p.join(mine)
}

// step changes a part's step.
func (c pileCard) step(part *pilePart, change func(s *hydraStep)) {
	c.mu.Lock()
	if c.shut || part.over {
		c.mu.Unlock()
		return
	}
	c.run.mu.Lock()
	change(&c.run.rec.Steps[part.step])
	c.run.mu.Unlock()
	c.mu.Unlock()
	c.run.push(true)
}

// show has the card say who is at a part.
func (c pileCard) show(part *pilePart) {
	c.step(part, func(s *hydraStep) { // under pileRun.mu
		s.Status, s.Device, s.Owner, s.Model, s.Local, s.Also, s.AlsoModel = "waiting", "", "", "", false, "", ""
		for _, g := range part.goes {
			switch {
			case g.device == "":
			case s.Device == "":
				s.Status, s.Device, s.Owner, s.Model, s.Local = "running", g.name, g.owner, g.model, g.local
				if s.Started.IsZero() {
					s.Started = time.Now()
				}
			default:
				s.Also, s.AlsoModel = g.name, g.model
			}
		}
	})
}

// back notes what went back to its model.
func (c pileCard) back(g *pileGo, _ []int, said []string) int {
	what := ""
	for _, s := range said[:min(2, len(said))] {
		what = strings.TrimSpace(what + " " + onlyWhy(s))
	}
	if len(said) > 2 {
		what += fmt.Sprintf(" And %d more like this.", len(said)-2)
	}
	c.run.mu.Lock()
	at := len(c.run.rec.Pile.Back)
	c.run.rec.Pile.Back = append(c.run.rec.Pile.Back, TaskPileBack{Step: c.run.rec.Steps[g.part.step].ID, Device: g.name, What: what, Open: true})
	c.run.rec.Steps[g.part.step].Back++
	c.run.mu.Unlock()
	c.run.push(true)
	return at
}

func (c pileCard) cameBack(at int, left []int) {
	c.run.mu.Lock()
	b := &c.run.rec.Pile.Back[at]
	b.Mended, b.Open = len(left) == 0, false
	c.run.mu.Unlock()
	c.run.push(true)
}

// mostOfAll is the model that did the most parts, and its computer.
func mostOfAll(steps []hydraStep) (model, device, owner string) {
	n, most := map[string]int{}, 0
	for _, s := range steps {
		if s.Status != "done" {
			continue
		}
		if n[s.Device+"\x00"+s.Model]++; n[s.Device+"\x00"+s.Model] > most {
			most, model, device, owner = n[s.Device+"\x00"+s.Model], s.Model, s.Device, s.Owner
		}
	}
	return model, device, owner
}
