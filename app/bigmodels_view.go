package main

// What the page shows of the big models: the cards under Models → Browse (one for each of the list), and a row for
// each one that's here or on its way (web/big-models.js draws both).

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"
)

// BigModelsView is the cards.
type BigModelsView struct {
	// WhyNot: this computer can't run any of them. Said once, over the cards.
	WhyNot string    `json:"why_not,omitempty"`
	Cards  []BigCard `json:"cards"`
}

// BigCard is one of the list, for this computer.
type BigCard struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	About       string `json:"about"` // whole sentences: what it's good for, what it takes and how fast it is here
	Repo        string `json:"repo"`  // where its files are on Hugging Face
	Bytes       int64  `json:"bytes"`
	Eyes        bool   `json:"eyes,omitempty"` // its vision file is among them
	Released    string `json:"released"`
	Licence     string `json:"licence"`
	LicenceNote string `json:"licence_note,omitempty"`
	Fit         string `json:"fit"` // as the other cards have it: comfortable, slow, too_big, unknown; unsupported with a WhyNot
	// TokS is what it writes here in tokens a second, as the other cards say it: as it has, once it has answered here.
	TokS float64 `json:"tok_s,omitempty"`
	// Here: how it's here already: "engines.json" (the person set it up themselves) or "yours" (a file of theirs, or
	// one from another page). One with a row of its own (BigRow.Offer) says there how it stands.
	Here   string `json:"here,omitempty"`
	HereAs string `json:"here_as,omitempty"` // the name it has there
}

// BigRow is one that's here, or on its way.
type BigRow struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Offer string `json:"offer,omitempty"`
	Page  string `json:"page,omitempty"` // its page on Hugging Face, for one that isn't in the list
	// State: waiting (for another one), drive (for its drive), getting, checking, readying (its first getting ready),
	// stopped, failed, ready.
	State string  `json:"state"`
	Bytes int64   `json:"bytes"`          // the whole model
	Done  int64   `json:"done,omitempty"` // of it: that's here, or, while it's checked, that was read back
	Of    int64   `json:"of,omitempty"`   // so many to read back
	Rate  float64 `json:"rate,omitempty"` // bytes a second, lately
	Left  int     `json:"left,omitempty"` // seconds to go, at that rate
	Say   string  `json:"say,omitempty"`  // what it waits for, or why it can't go on: whole sentences
	After string  `json:"after,omitempty"`
	Drive string  `json:"drive,omitempty"` // the name of the drive it's on ("": this computer's own)
	Away  bool    `json:"away,omitempty"`  // that isn't plugged in
	// Copies are the names of the drives with a copy of it that Chimera made (drives.go): they go with it, but for one on
	// a drive that isn't plugged in (CopiesAway, of the same names).
	Copies     []string `json:"copies,omitempty"`
	CopiesAway []string `json:"copies_away,omitempty"`
	Own        bool     `json:"own,omitempty"`  // the person's own file: it stays when it's taken off Chimera
	Runs       []string `json:"runs,omitempty"` // the engines in engines.json that load one of the files that go with it
	// Engine: it's among the engines, whose row it shares. One that's ready and isn't is one this computer can't run
	// (any more), or whose id the person gave to an engine of their own.
	Engine bool `json:"engine,omitempty"`
}

// View is the cards: those that fit first, then the slow ones, then those that are too big.
func (b *BigModels) View() BigModelsView {
	if b == nil {
		return BigModelsView{Cards: []BigCard{}}
	}
	v := BigModelsView{WhyNot: b.whyNot(), Cards: []BigCard{}}
	sys := b.app.sysInfo()
	all, own := b.all(), b.driveSpeed("", sys)
	for _, o := range bigOffers() {
		build, drive := o.buildFor(sys.RAMGB), own
		for _, m := range all {
			if m.Offer == o.ID { // as it's here
				build.bigTraits, build.Files = m.bigTraits, nil
				for _, f := range m.Files {
					build.Files = append(build.Files, f.bigFileSpec)
				}
				if m.Drive != "" {
					drive = b.driveSpeed(m.Dir, sys)
				}
			}
		}
		fit, spoke := bigFitOf(build.size(), bigBudget(sys), drive), b.spoke(o.ID)
		c := BigCard{ID: o.ID, Name: o.Name, Repo: build.Files[0].Repo, Released: o.Released, Licence: o.Licence, LicenceNote: o.LicenceNote, Bytes: build.bytes(), Eyes: hasEyes(build.Files), Fit: fit.State}
		if v.WhyNot != "" {
			c.About, c.Fit = o.About, "unsupported"
		} else {
			c.About = o.About + " " + b.takes(build.bytes(), fit, spoke, sys)
			if c.TokS = cmp.Or(spoke, fit.Tokens); fit.State == "too_big" && spoke == 0 {
				c.TokS = 0
			}
		}
		if as := b.app.engines.setUpAs(o.Same); as != "" {
			c.Here, c.HereAs = "engines.json", as
		}
		for _, m := range all {
			if m.Offer == "" && m.State == bigReady && (sameModel(m.Name, o.Same) || sameModel(m.Files[0].SaveAs, o.Same)) {
				c.Here, c.HereAs = "yours", m.Name
			}
		}
		v.Cards = append(v.Cards, c)
	}
	order := map[string]int{"slow": 1, "too_big": 2} // the others first, in the list's own order
	slices.SortStableFunc(v.Cards, func(x, y BigCard) int { return cmp.Compare(order[x.Fit], order[y.Fit]) })
	return v
}

// driveSpeed is how fast the drive with path reads, in GB a second: as InferSSD measured it, else as it was tested on
// the Models page, else what such a computer's own drive does.
func (b *BigModels) driveSpeed(path string, sys SysInfo) float64 {
	own := path == "" || bigMountOf(path) == ""
	if path == "" {
		path = b.home()
	}
	if b.app.ssd != nil {
		if v := b.app.ssd.DriveSpeed(path); v > 0 {
			return v
		}
	}
	if own && b.app.drives != nil {
		if v := b.app.drives.lastRead(); v > 0 {
			return v / 1e9
		}
	}
	return bigDrive(sys)
}

// spoke is how many tokens a second an engine has written here, once it has answered (0: it hasn't).
func (b *BigModels) spoke(id string) float64 {
	if b.app.perf == nil {
		return 0
	}
	if p := b.app.perf.Get(enginePrefix + id); p.Runs > 0 {
		return p.TokS
	}
	return 0
}

// takes says what a model takes of this computer, and how fast it is here.
func (b *BigModels) takes(bytes int64, f bigFit, spoke float64, sys SysInfo) string {
	s := fmt.Sprintf("Takes %s on your drive", gbWords(bytes))
	switch {
	case spoke > 0:
		return s + fmt.Sprintf(" and up to %d GB of memory while it runs. Here it has written %s so far.", bigCapGB(sys), bigWords(spoke))
	case f.State == "unknown":
		return s + "."
	case f.State == "too_big":
		return s + ". " + bigTooBig(f)
	}
	return s + fmt.Sprintf(" and up to %d GB of memory while it runs, and writes %s here.", bigCapGB(sys), bigWords(f.Tokens))
}

// Rows are those that are here or on their way, in the order they came in.
func (b *BigModels) Rows() []BigRow {
	out := []BigRow{}
	if b == nil {
		return out
	}
	can := b.whyNot() == ""
	b.mu.Lock()
	run := b.run
	b.mu.Unlock()
	for _, m := range b.all() {
		r := BigRow{ID: m.ID, Name: m.Name, Offer: m.Offer, Page: m.Page, State: m.State, Bytes: m.bytes(), Done: m.Have, Say: m.Why, Own: m.Own}
		lost := m.lost()
		if m.Drive != "" {
			r.Drive, r.Away = bigDriveName(m.Drive), !lost && !m.there()
		}
		switch {
		case m.State == bigReady:
			r.Done, r.Engine = 0, can && b.app.engines.isBig(m.ID)
			r.Copies, r.CopiesAway = b.app.engines.copiesOn(m.ID)
			r.Runs = b.app.engines.theirsOn(m.goes(b.app.engines.copiesOf(m.ID)))
		case m.State != bigGetting:
		case run != nil && run.id == m.ID:
			run.row(&r)
		case lost: // it's plugged in: waiting for it would be for ever
			r.State, r.Done, r.Say = bigFailed, 0, fmt.Sprintf("Its folder isn't on %s any more. Press Go on to download it again from the start.", r.Drive)
		case r.Away || b.isHeld(m.Drive):
			r.State, r.Say = "drive", fmt.Sprintf("Waiting for %s: plug it in and this goes on.", r.Drive)
		default:
			r.State = "waiting"
			if run != nil {
				if o := b.find(run.id); o != nil {
					r.After = o.Name
				}
			}
		}
		out = append(out, r)
	}
	return out
}

// row is how the download under way stands.
func (r *bigRun) row(v *BigRow) {
	r.mu.Lock()
	phase, since, say, get, there, of := r.phase, r.since, r.say, r.get, r.there, r.toCheck
	r.mu.Unlock()
	switch phase {
	case "place":
		v.State = "getting"
		if v.Drive != "" && time.Since(since) > 3*time.Second {
			v.Say = fmt.Sprintf("Waiting for %s. If macOS asks whether Chimera may use it, click Allow.", v.Drive)
		}
		return
	case "check":
		v.State, v.Done, v.Of = "checking", r.checked.Load(), of
		return
	case "ready", "measure":
		v.State, v.Done, v.Say = "readying", 0, firstOf(say, "Getting it ready…")
		return
	}
	v.State, v.Done = "getting", there
	if get == nil {
		return
	}
	v.Done += get.have.Load()
	rate, why, until := r.line.state()
	switch {
	case why == "net":
		v.Say = "Waiting for the internet…"
	case why == "slow" && time.Until(until) > 20*time.Second:
		v.Say = "Hugging Face asked for a pause. It goes on at " + until.Format("3:04 PM") + "."
	case why != "":
		v.Say = "Waiting for Hugging Face…"
	case rate > 0:
		v.Rate = roundRate(rate)
		v.Left = int(math.Ceil(float64(v.Bytes-v.Done) / rate))
	}
}

// roundRate leaves a speed as many figures as anyone reads: it goes to the page every second and a half.
func roundRate(v float64) float64 {
	if v <= 0 {
		return 0
	}
	step := math.Pow(10, math.Floor(math.Log10(v))-1)
	return math.Round(v/step) * step
}

// bigName is a name for a model out of its file's: "Qwen4-35B-A3B-UD-Q4_K_XL" of "…-00001-of-00002.gguf".
func bigName(file string) string {
	if m := ggufSplitRe.FindStringSubmatch(file); m != nil {
		return m[1]
	}
	return strings.TrimSuffix(strings.TrimSuffix(file, ".gguf"), ".GGUF")
}
