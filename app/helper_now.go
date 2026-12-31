package main

import (
	"slices"
	"strings"
	"time"
)

// What each helper is doing at this moment, for its mark in the chat's Helpers panel (web/marks.js; the user's ask,
// Dec 21 2026: an animation of what a helper does; since Dec 28 2026 the mark turns into an icon for it, and back).
// A job another computer has is being read there until its first word, thought about while thinking comes in,
// and written once its answer does. A computer making pictures and 3D shapes for a game is drawing one or
// making one in 3D.
const (
	nowReading  = "reading"
	nowThinking = "thinking"
	nowWriting  = "writing"
	nowDrawing  = "drawing"
	nowModeling = "modeling"
	// A job's page, once it's written (job_mend.go): walked through here, and then fixed by its writer.
	nowChecking = "checking"
	nowFixing   = "fixing"
	// A job with tools (job_hands.go): what it asked for is looked up, or tried out, here.
	nowSearching = "searching"
	nowTrying    = "trying"
)

// nowDoing follows one request on another computer: what it does goes by what comes back from it.
type nowDoing struct {
	is  string
	say func(string) // told each time it changes
}

func (n *nowDoing) set(doing string) {
	if n.is == doing {
		return
	}
	n.is = doing
	if n.say != nil {
		n.say(doing)
	}
}

// heard takes a piece of what came back: words of the answer, or of its thinking. A blank piece (some
// models begin with one) says nothing, and one that thinks again after it began to answer goes on writing.
func (n *nowDoing) heard(content, thinking string) {
	switch {
	case strings.TrimSpace(content) != "":
		n.set(nowWriting)
	case strings.TrimSpace(thinking) != "" && n.is != nowWriting:
		n.set(nowThinking)
	}
}

// askNow is a question that ask_computer has another computer answering, while it does. Several may be open at once: ID is which
// of its reply's this is. Over: it's answered, or nobody will.
type askNow struct {
	ID    int    `json:"id"`
	Over  bool   `json:"over,omitempty"`
	On    string `json:"on"` // the computer ("" while none has it)
	Model string `json:"model,omitempty"`
	Task  string `json:"task,omitempty"`
	Doing string `json:"doing,omitempty"`
}

// withAsking is the questions of a step with what's new of one of them. One that's answered still says who had it.
func withAsking(asks []genEvent, ev genEvent) []genEvent {
	if ev.Asking == nil {
		return asks
	}
	i := slices.IndexFunc(asks, func(o genEvent) bool { return o.Asking.ID == ev.Asking.ID })
	switch {
	case i < 0 && ev.Asking.Over: // nobody ever had it
		return asks
	case i < 0:
		return append(asks, ev)
	}
	asks = slices.Clone(asks) // a window that has just opened may be reading them
	if now := *asks[i].Asking; ev.Asking.Over {
		now.Over, now.Doing = true, ""
		asks[i].Asking = &now
	} else {
		asks[i] = ev
	}
	return asks
}

// makerNow is another computer making pictures and 3D shapes for a reply's game (assets_make.go): what it does
// now, and what it has made. Kept on the reply, so the panel still says who made what.
type makerNow struct {
	On    string   `json:"on"`
	Doing string   `json:"doing,omitempty"` // drawing or modeling ("": nothing right now)
	What  string   `json:"what,omitempty"`  // "3D shape of crate"
	Made  []string `json:"made,omitempty"`
	Not   []string `json:"not,omitempty"`  // what it was given and couldn't make (another computer makes it then, or none)
	Why   string   `json:"why,omitempty"`  // and why, the last time
	Secs  float64  `json:"secs,omitempty"` // how long it has worked, all in
	Over  bool     `json:"over,omitempty"` // nothing is left to make: it isn't waiting for its next one
	began time.Time
}

// What a maker's steps are, in words: a character's drawing, a prop's picture, and the 3D shape made from one.
var makerWords = map[string]string{"draw": "Drawing of ", "picture": "Picture of ", "surface": "Texture of ", "mesh": "3D shape of "}

// makerStartsLocked and makerEndsLocked keep what another computer does, and tell whoever shows it. This
// computer's own steps aren't a helper's: the line under the reply says those.
func (r *assetRun) makerStartsLocked(m assetMaker, s *assetStep) {
	if m.Device == "" || makerWords[s.kind] == "" {
		return
	}
	i := slices.IndexFunc(r.others, func(o *makerNow) bool { return o.On == m.Name })
	if i < 0 {
		i = len(r.others)
		r.others = append(r.others, &makerNow{On: m.Name})
	}
	o := r.others[i]
	o.Doing, o.What, o.began = nowDrawing, makerWords[s.kind]+s.job.made.Name, time.Now()
	if s.kind == "mesh" {
		o.Doing = nowModeling
	}
	r.tellMakersLocked()
}

func (r *assetRun) makerEndsLocked(m assetMaker, s *assetStep, err error) {
	i := slices.IndexFunc(r.others, func(o *makerNow) bool { return o.On == m.Name && o.Doing != "" })
	if m.Device == "" || i < 0 {
		return
	}
	o := r.others[i]
	o.Secs += time.Since(o.began).Seconds()
	switch {
	case r.ctx.Err() != nil || s.beaten: // stopped, or another computer made it first: it neither made it nor failed
	case err != nil:
		o.Not, o.Why = append(o.Not, o.What), cutRunes(strings.TrimSpace(err.Error()), 600)
	default:
		o.Made = append(o.Made, o.What)
	}
	o.Doing, o.What = "", ""
	r.tellMakersLocked()
}

func (r *assetRun) tellMakersLocked() {
	if r.tell != nil {
		r.tell(r.makersLocked())
	}
}

func (r *assetRun) makersLocked() []makerNow {
	out := make([]makerNow, len(r.others))
	for i, o := range r.others {
		out[i] = *o
		out[i].Made, out[i].Not = slices.Clone(o.Made), slices.Clone(o.Not)
	}
	return out
}

// makersOver tells whoever shows the makers that nothing is left to make, once Make is done, and gives who
// made what.
func (r *assetRun) makersOver() []makerNow {
	r.mu.Lock()
	defer r.mu.Unlock()
	made := atRest(r.makersLocked())
	if r.tell != nil && len(made) > 0 {
		r.tell(made)
	}
	return made
}

// atRest is makers with nothing going on: as a finished reply keeps them.
func atRest(ms []makerNow) []makerNow {
	out := slices.Clone(ms)
	for i := range out {
		out[i].Doing, out[i].What, out[i].Over = "", "", true
	}
	return out
}

// joinMakers is the makers of a reply that asked for things more than once, a computer once.
func joinMakers(before, now []makerNow) []makerNow {
	out := slices.Clone(before)
	for _, n := range now {
		i := slices.IndexFunc(out, func(o makerNow) bool { return o.On == n.On })
		if i < 0 {
			out = append(out, n)
			continue
		}
		o := out[i]
		o.Doing, o.What, o.Over, o.Secs = n.Doing, n.What, n.Over, o.Secs+n.Secs
		o.Made, o.Not = append(slices.Clone(o.Made), n.Made...), append(slices.Clone(o.Not), n.Not...)
		if n.Why != "" {
			o.Why = n.Why
		}
		out[i] = o
	}
	return out
}
