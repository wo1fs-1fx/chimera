package main

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// ---------- a made-up machine, and rounds settled as Snap settles them ----------

// stPart is a part of the settle tests' made-up machine: a box of size dims round loc, unturned.
func stPart(name, parent string, loc, dims [3]float64) VMCPart {
	return VMCPart{Name: name, Type: "MESH", Parent: parent, Loc: loc, Rot: [4]float64{1, 0, 0, 0},
		Scale: [3]float64{1, 1, 1}, Box: stBox(loc, dims), Dims: dims, Verts: 8, Faces: 6, Geo: "geo-" + name,
		Mats: []string{"Orange"}, MatHash: "orange", Render: true}
}

func stBox(mid, dims [3]float64) [2][3]float64 {
	return [2][3]float64{
		{mid[0] - dims[0]/2, mid[1] - dims[1]/2, mid[2] - dims[2]/2},
		{mid[0] + dims[0]/2, mid[1] + dims[1]/2, mid[2] + dims[2]/2},
	}
}

// stExcavator is round 0 of a made-up excavator: its boom too long, its door on the wrong side, the arm
// hanging from the boom and the bucket from the arm.
func stExcavator() VMCFacts {
	return VMCFacts{Version: 1, Kind: "blend", Units: "m", Views: map[string]VMCViewFacts{}, Parts: []VMCPart{
		stPart("Track_L", "", [3]float64{0, 1, 0.4}, [3]float64{3.5, 0.6, 0.8}),
		stPart("Track_R", "", [3]float64{0, -1, 0.4}, [3]float64{3.5, 0.6, 0.8}),
		stPart("Cab", "", [3]float64{-0.3, 0.3, 1.8}, [3]float64{1, 1, 1.4}),
		stPart("Cab_Door_L", "Cab", [3]float64{-0.3, -0.21, 1.7}, [3]float64{0.7, 0.02, 1.1}),
		stPart("Cab_Window_L", "Cab", [3]float64{-0.3, 0.81, 2.1}, [3]float64{0.6, 0.02, 0.62}),
		stPart("Cab_Window_R", "Cab", [3]float64{0.21, 0.3, 2.1}, [3]float64{0.02, 0.6, 0.62}),
		stPart("Counterweight", "", [3]float64{-1.6, 0, 1.2}, [3]float64{0.6, 2, 0.8}),
		stPart("Boom_Body", "", [3]float64{1.5, 0, 2.2}, [3]float64{2.9, 0.4, 0.5}),
		stPart("Arm_Body", "Boom_Body", [3]float64{3.2, 0, 1.6}, [3]float64{1.8, 0.3, 0.4}),
		stPart("Bucket", "Arm_Body", [3]float64{4.2, 0, 0.8}, [3]float64{0.8, 1, 0.7}),
		stPart("Blade", "", [3]float64{1.8, 0, 0.3}, [3]float64{0.3, 2, 0.5}),
	}}
}

// stEdit is f with the named part changed (the parts copied: earlier rounds' facts stay as they were).
func stEdit(f VMCFacts, name string, edits ...func(*VMCPart)) VMCFacts {
	out := f
	out.Parts = slices.Clone(f.Parts)
	for i := range out.Parts {
		if out.Parts[i].Name == name {
			for _, e := range edits {
				e(&out.Parts[i])
			}
			return out
		}
	}
	panic("the made-up machine has no part " + name)
}

// stSize sets a part's size along an axis (0 X, 1 Y, 2 Z), about its box's middle.
func stSize(axis int, size float64) func(*VMCPart) {
	return func(p *VMCPart) {
		mid := vmcStBoxMid(p.Box)
		p.Dims[axis] = size
		p.Box = stBox(mid, p.Dims)
	}
}

func stShift(d [3]float64) func(*VMCPart) {
	return func(p *VMCPart) {
		p.Loc = vmcStAdd(p.Loc, d)
		p.Box = [2][3]float64{vmcStAdd(p.Box[0], d), vmcStAdd(p.Box[1], d)}
	}
}

// stTurn turns a part by q about pivot (as a part hanging from another turns about the other's origin).
func stTurn(q vmcStQuat, pivot [3]float64) func(*VMCPart) {
	return func(p *VMCPart) {
		p.Loc = vmcStAdd(q.apply(vmcStSub(p.Loc, pivot)), pivot)
		mid := vmcStAdd(q.apply(vmcStSub(vmcStBoxMid(p.Box), pivot)), pivot)
		half := q.turnedHalf(vmcStBoxHalf(p.Box))
		p.Box = [2][3]float64{vmcStSub(mid, half), vmcStAdd(mid, half)}
		p.Rot = q.mul(vmcStQuat(p.Rot).unit())
	}
}

// stFacing sets which way a part faces, leaving it where it is.
func stFacing(q vmcStQuat) func(*VMCPart) { return func(p *VMCPart) { p.Rot = q } }

func stPaint(hash string) func(*VMCPart) { return func(p *VMCPart) { p.MatHash = hash } }

func stRemove(f VMCFacts, name string) VMCFacts {
	out := f
	out.Parts = slices.DeleteFunc(slices.Clone(f.Parts), func(p VMCPart) bool { return p.Name == name })
	return out
}

func stAdd(f VMCFacts, p VMCPart) VMCFacts {
	out := f
	out.Parts = append(slices.Clone(f.Parts), p)
	return out
}

// stQuat is a turn of deg degrees about an axis (0 X, 1 Y, 2 Z).
func stQuat(axis int, deg float64) vmcStQuat {
	h := deg * math.Pi / 360
	q := vmcStQuat{math.Cos(h), 0, 0, 0}
	q[axis+1] = math.Sin(h)
	return q
}

func stPartOf(f VMCFacts, name string) VMCPart {
	for _, p := range f.Parts {
		if p.Name == name {
			return p
		}
	}
	panic("no part " + name)
}

// stCompare is what changed from prev to cur, as the comparison says it: each part's changes
// (vmcPartChanges, which the comparison uses too), parts added and removed, the renames given (old: new),
// and a part given as having moved with another (part: the other) as one followed line.
func stCompare(prev, cur VMCFacts, followed, renamed map[string]string) []VMCChange {
	pm, cm := vmcStParts(prev.Parts), vmcStParts(cur.Parts)
	oldOf := map[string]string{}
	for o, n := range renamed {
		oldOf[n] = o
	}
	scale := vmcSceneScale(cur)
	var out []VMCChange
	for _, p := range cur.Parts {
		was := p.Name
		if o, ok := oldOf[p.Name]; ok {
			was = o
			out = append(out, VMCChange{Part: p.Name, Kind: "renamed", Words: "renamed from " + o})
		}
		b, ok := pm[was]
		if !ok {
			out = append(out, VMCChange{Part: p.Name, Kind: "added", Words: "added"})
			continue
		}
		ch := vmcPartChanges(b, p, scale, cur.Units)
		if with := followed[p.Name]; with != "" && len(ch) > 0 {
			ch = []VMCChange{{Part: p.Name, Kind: "moved", Words: "moved with " + with, Followed: with}}
		}
		out = append(out, ch...)
	}
	for _, p := range prev.Parts {
		if _, ok := cm[p.Name]; !ok && renamed[p.Name] == "" {
			out = append(out, VMCChange{Part: p.Name, Kind: "removed", Words: "removed"})
		}
	}
	return out
}

// stAsk is a round's request, and what the comparison says beyond the facts' own changes.
type stAsk struct {
	words    string
	parts    []string
	kept     []string // parts the words keep or praise (Snap reads them from the words)
	markup   bool     // the request came with markup (asked by markup when it named parts, unless by says)
	by       string   // Asked.By, when the test says
	followed map[string]string
	renamed  map[string]string
	changes  []VMCChange // changes the comparison gives besides those it measures
	score    map[string]float64
}

// stRun settles rounds as Snap does: each compared with the last round kept, the settled file read back
// from its JSON between rounds (each snap is a process of its own), and with the ratchet on, a round it
// rejects settling nothing.
type stRun struct {
	t       *testing.T
	s       VMCSettledFile
	facts   []VMCFacts
	rounds  []VMCRound
	ratchet bool
}

func stStart(t *testing.T, f0 VMCFacts) *stRun {
	return &stRun{t: t, facts: []VMCFacts{f0}, rounds: []VMCRound{{N: 0, Base: -1}}}
}

func (r *stRun) last() VMCFacts { return r.facts[len(r.facts)-1] }

func (r *stRun) round(ask stAsk, cur VMCFacts) VMCRound {
	r.t.Helper()
	n := len(r.rounds)
	base := 0
	for i := n - 1; i >= 0; i-- {
		if !r.rounds[i].Rejected {
			base = i
			break
		}
	}
	prev := r.facts[base]
	round := VMCRound{N: n, Base: base, Score: ask.score, Asked: VMCAsked{Words: ask.words, Parts: ask.parts, Kept: ask.kept, By: ask.by}}
	if ask.markup {
		round.Asked.Markup = []string{"markup/three-quarter.png"}
		if round.Asked.By == "" && len(ask.parts) > 0 {
			round.Asked.By = "markup"
		}
	}
	if round.Asked.By == "" && len(ask.parts) > 0 {
		round.Asked.By = "words"
	}
	round.Changes = append(stCompare(prev, cur, ask.followed, ask.renamed), ask.changes...)
	for i := range round.Changes {
		if slices.Contains(ask.parts, round.Changes[i].Part) {
			round.Changes[i].Asked = true
		}
	}
	prevJSON, _ := json.Marshal(prev)
	before := vmcCloneSettled(r.s)
	r.s.Prev = &prev
	vmcSettleRound(&r.s, &round, cur)
	r.s.Prev = nil
	if after, _ := json.Marshal(prev); string(after) != string(prevJSON) {
		r.t.Errorf("round %d: settling changed the base round's facts", n)
	}
	if r.ratchet {
		vmcRatchet(slices.Clone(r.rounds), &round)
		if round.Rejected {
			r.s = before
		}
	}
	r.s.Round = n
	b, err := json.Marshal(r.s)
	if err != nil {
		r.t.Fatalf("round %d: settled.json can't be written: %v", n, err)
	}
	var again VMCSettledFile
	if err := json.Unmarshal(b, &again); err != nil {
		r.t.Fatal(err)
	}
	r.s = again
	r.rounds = append(r.rounds, round)
	r.facts = append(r.facts, cur)
	return round
}

// stSettledIs checks the settlements in order, each "Part since state" ("Part.key since state" for a value).
func stSettledIs(t *testing.T, when string, s VMCSettledFile, want ...string) {
	t.Helper()
	var got []string
	for _, se := range s.Settled {
		name := se.Part
		if se.Key != "" {
			name += "." + se.Key
		}
		got = append(got, fmt.Sprintf("%s %d %s", name, se.Since, se.State))
	}
	if !slices.Equal(got, want) {
		t.Errorf("%s: settled %q, want %q", when, got, want)
	}
}

// stWaitingIs checks the candidates in order: "Part@round" a fix waiting to be accepted, "Part?round" a
// request still open.
func stWaitingIs(t *testing.T, when string, s VMCSettledFile, want ...string) {
	t.Helper()
	var got []string
	for _, c := range s.Candidates {
		mark := "?"
		if vmcCandidateIsFix(c) {
			mark = "@"
		}
		got = append(got, fmt.Sprintf("%s%s%d", c.Part, mark, c.Round))
	}
	if !slices.Equal(got, want) {
		t.Errorf("%s: waiting %q, want %q", when, got, want)
	}
}

// stBrokenIs checks a round's broken settlements: "Part since", and " back" when it's back toward the
// state the person rejected.
func stBrokenIs(t *testing.T, when string, r VMCRound, want ...string) {
	t.Helper()
	var got []string
	for _, b := range r.Broken {
		s := fmt.Sprintf("%s %d", b.Part, b.Since)
		if b.Back {
			s += " back"
		}
		got = append(got, s)
	}
	if !slices.Equal(got, want) {
		t.Errorf("%s: broken %q, want %q (%+v)", when, got, want, r.Broken)
	}
}

func stHasNote(r VMCRound, note string) bool {
	return slices.ContainsFunc(r.Notes, func(n string) bool { return strings.Contains(n, note) })
}

func stNear(a, b [3]float64) bool { return vmcStDist(a, b) < 1e-9 }

var (
	stBoomShorter = func(f VMCFacts) VMCFacts { return stEdit(f, "Boom_Body", stSize(0, 2.6)) }
	stTracks      = func(f VMCFacts) VMCFacts {
		return stEdit(stEdit(f, "Track_L", stSize(1, 0.5)), "Track_R", stSize(1, 0.5))
	}
	stWindows = func(f VMCFacts) VMCFacts {
		return stEdit(stEdit(f, "Cab_Window_L", stSize(2, 0.5)), "Cab_Window_R", stSize(2, 0.5))
	}
	stAskBoom    = stAsk{words: "the boom is too long", parts: []string{"Boom_Body"}}
	stAskTracks  = stAsk{words: "the tracks are too wide", parts: []string{"Track_L", "Track_R"}}
	stAskWindows = stAsk{words: "make the cab windows shorter", parts: []string{"Cab_Window_L", "Cab_Window_R"}}
)

// stBoomSettled is a run whose boom was shortened on request in round 1 and accepted in round 2 (asked
// about the tracks).
func stBoomSettled(t *testing.T) *stRun {
	t.Helper()
	run := stStart(t, stExcavator())
	run.round(stAskBoom, stBoomShorter(run.last()))
	run.round(stAskTracks, stTracks(run.last()))
	stSettledIs(t, "the boom, settled", run.s, "Boom_Body 1 holds")
	return run
}

// ---------- the rule, a step at a time ----------

func TestAFixOnRequestSettlesWhenTheNextRequestDoesntNameIt(t *testing.T) {
	run := stStart(t, stExcavator())
	r1 := run.round(stAskBoom, stBoomShorter(run.last()))
	stSettledIs(t, "round 1", run.s)
	stWaitingIs(t, "round 1", run.s, "Boom_Body@1")
	if len(r1.Settled)+len(r1.Broken)+len(r1.Open)+len(r1.Unsettled) != 0 {
		t.Errorf("round 1 settled, broke or left open something: %+v", r1)
	}

	r2 := run.round(stAskTracks, stTracks(run.last()))
	stSettledIs(t, "round 2", run.s, "Boom_Body 1 holds")
	stWaitingIs(t, "round 2", run.s, "Track_L@2", "Track_R@2")
	if !slices.Equal(r2.Settled, []string{"Boom_Body"}) {
		t.Errorf("round 2 says it settled %v", r2.Settled)
	}
	se := run.s.Settled[0]
	if se.By != "accepted" || se.Request != "the boom is too long" || se.Settled.Dims[0] != 2.6 ||
		se.Rejected == nil || se.Rejected.Dims[0] != 2.9 {
		t.Errorf("the boom's settlement is %+v", se)
	}

	// A request that names nothing and changes nothing says yes too.
	r3 := run.round(stAsk{words: "nice, thanks"}, run.last())
	stSettledIs(t, "round 3", run.s, "Boom_Body 1 holds", "Track_L 2 holds", "Track_R 2 holds")
	stWaitingIs(t, "round 3", run.s)
	if !slices.Equal(r3.Settled, []string{"Track_L", "Track_R"}) {
		t.Errorf("round 3 says it settled %v", r3.Settled)
	}
}

func TestAFixAskedAboutAgainIsntAcceptedUntilLater(t *testing.T) {
	run := stStart(t, stExcavator())
	left := stEdit(run.last(), "Cab_Door_L", stShift([3]float64{0, 1.02, 0}))
	run.round(stAsk{words: "the cab door is on the wrong side", parts: []string{"Cab_Door_L"}}, left)
	higher := stEdit(left, "Cab_Door_L", stShift([3]float64{0, 0, 0.1}))
	r2 := run.round(stAsk{words: "the door's still too low", parts: []string{"Cab_Door_L"}}, higher)
	stSettledIs(t, "round 2", run.s)
	stWaitingIs(t, "round 2", run.s, "Cab_Door_L@2")
	if len(r2.Settled) != 0 {
		t.Errorf("a fix asked about again settled: %v", r2.Settled)
	}
	c := run.s.Candidates[0]
	if c.Request != "the door's still too low" || !stNear(c.Before.Loc, stPartOf(left, "Cab_Door_L").Loc) ||
		!stNear(c.After.Loc, stPartOf(higher, "Cab_Door_L").Loc) {
		t.Errorf("the second fix waits as %+v", c)
	}

	run.round(stAskWindows, stWindows(higher))
	stSettledIs(t, "round 3", run.s, "Cab_Door_L 2 holds")
	se := run.s.Settled[0]
	if se.Rejected == nil || !stNear(se.Rejected.Loc, stPartOf(left, "Cab_Door_L").Loc) || se.Request != "the door's still too low" {
		t.Errorf("the door settled as %+v: what was rejected is round 1's door", se)
	}
}

func TestASettledPartChangedWithoutBeingAskedIsCaught(t *testing.T) {
	run := stStart(t, stExcavator())
	bucket := stPartOf(run.last(), "Bucket").Loc
	turned := stEdit(run.last(), "Bucket", stTurn(stQuat(2, 180), bucket))
	run.round(stAsk{words: "the bucket teeth face the wrong way", parts: []string{"Bucket"}}, turned)
	wider := stEdit(turned, "Blade", stSize(1, 2.3))
	run.round(stAsk{words: "make the blade wider", parts: []string{"Blade"}}, wider)
	stSettledIs(t, "round 2", run.s, "Bucket 1 holds")

	// Round 3 was asked about the windows, and moved the bucket too.
	f3 := stEdit(stWindows(wider), "Bucket", stShift([3]float64{0.3, 0, 0}))
	r3 := run.round(stAskWindows, f3)
	stBrokenIs(t, "round 3", r3, "Bucket 1")
	b := r3.Broken[0]
	if b.Request != "the bucket teeth face the wrong way" || b.Change != "moved 0.30 m along +X" {
		t.Errorf("the break says %+v", b)
	}
	want := `BROKEN: Bucket moved 0.30 m along +X, unasked. It was settled in round 1 ("the bucket teeth face the wrong way").`
	if got := vmcBrokenWords(b); got != want {
		t.Errorf("in the command's words:\n got %s\nwant %s", got, want)
	}
	stSettledIs(t, "round 3", run.s, "Bucket 1 broken", "Blade 2 holds")
	if run.s.Settled[0].BrokenIn != 3 {
		t.Errorf("broken in round %d, not 3", run.s.Settled[0].BrokenIn)
	}
	for _, c := range r3.Changes {
		switch {
		case c.Part == "Bucket" && (c.Settled != 1 || c.Asked):
			t.Errorf("the bucket's change doesn't say it's settled since round 1: %+v", c)
		case c.Part != "Bucket" && c.Settled != 0:
			t.Errorf("a change of a part that isn't settled says it is: %+v", c)
		}
	}

	// It stays broken in the rounds after, until it's put back, still saying when it broke.
	r4 := run.round(stAsk{words: "make the counterweight narrower", parts: []string{"Counterweight"}},
		stEdit(f3, "Counterweight", stSize(1, 1.8)))
	stBrokenIs(t, "round 4", r4, "Bucket 1")
	if se := run.s.Settled[0]; se.State != "broken" || se.BrokenIn != 3 {
		t.Errorf("still broken in round 4 it reads %+v", se)
	}
}

func TestASettledPartPutBackToWhatWasRejectedIsBack(t *testing.T) {
	run := stBoomSettled(t)
	f3 := stEdit(stWindows(run.last()), "Boom_Body", stSize(0, 2.9))
	r3 := run.round(stAskWindows, f3)
	stBrokenIs(t, "round 3", r3, "Boom_Body 1 back")
	if r3.Broken[0].Change != "resized: X size 2.60 to 2.90 m" {
		t.Errorf("the break says %q", r3.Broken[0].Change)
	}
	// Shortened past what was settled instead, it's broken, not back.
	f4 := stEdit(stEdit(f3, "Counterweight", stSize(1, 1.8)), "Boom_Body", stSize(0, 2.3))
	r4 := run.round(stAsk{words: "make the counterweight narrower", parts: []string{"Counterweight"}}, f4)
	stBrokenIs(t, "round 4", r4, "Boom_Body 1")

	// A bucket turned back the way it faced before it was fixed is back too; moved on top of that, the
	// turn (what the fix was) decides.
	run = stStart(t, stExcavator())
	at := stPartOf(run.last(), "Bucket").Loc
	run.round(stAsk{words: "the bucket faces the wrong way", parts: []string{"Bucket"}}, stEdit(run.last(), "Bucket", stTurn(stQuat(2, 180), at)))
	run.round(stAskBoom, stBoomShorter(run.last()))
	stSettledIs(t, "the bucket", run.s, "Bucket 1 holds")
	r3 = run.round(stAskTracks, stEdit(stTracks(run.last()), "Bucket", stTurn(stQuat(2, 180), at), stShift([3]float64{0, 0, 0.2})))
	stBrokenIs(t, "the bucket turned back", r3, "Bucket 1 back")
}

func TestABrokenSettlementPutBackHoldsAgain(t *testing.T) {
	for _, asked := range []bool{true, false} {
		t.Run(fmt.Sprintf("asked=%v", asked), func(t *testing.T) {
			run := stBoomSettled(t)
			f3 := stEdit(stWindows(run.last()), "Boom_Body", stSize(0, 2.9))
			stBrokenIs(t, "round 3", run.round(stAskWindows, f3), "Boom_Body 1 back")
			ask := stAsk{words: "put the boom back the way it was", parts: []string{"Boom_Body"}}
			f4 := stEdit(f3, "Boom_Body", stSize(0, 2.6))
			if !asked {
				ask = stAsk{words: "make the counterweight narrower", parts: []string{"Counterweight"}}
				f4 = stEdit(f4, "Counterweight", stSize(1, 1.8))
			}
			r4 := run.round(ask, f4)
			if len(r4.Broken)+len(r4.Unsettled)+len(r4.Open) != 0 {
				t.Errorf("put back, round 4 reads %+v", r4)
			}
			se := run.s.Settled[0]
			if se.Part != "Boom_Body" || se.State != "holds" || se.BrokenIn != 0 || se.Since != 1 || se.Request != "the boom is too long" {
				t.Errorf("put back, the boom's settlement is %+v", se)
			}
			if !stHasNote(r4, "Boom_Body holds again: it's back as it was settled in round 1.") {
				t.Errorf("round 4 doesn't say it holds again: %q", r4.Notes)
			}
		})
	}
}

func TestASettledPartTheRequestNamesIsFreeForThatRound(t *testing.T) {
	run := stBoomSettled(t)
	f2 := run.last()

	// Asked about and changed: taken off, and the change is the new fix (settled again by the rule).
	f3 := stEdit(f2, "Boom_Body", stSize(0, 2.4))
	r3 := run.round(stAsk{words: "the boom is still too long", parts: []string{"Boom_Body"}}, f3)
	if len(r3.Broken) != 0 || !slices.Equal(r3.Unsettled, []string{"Boom_Body"}) {
		t.Errorf("round 3: broken %v, unsettled %v", r3.Broken, r3.Unsettled)
	}
	stSettledIs(t, "round 3", run.s, "Track_L 2 holds", "Track_R 2 holds")
	stWaitingIs(t, "round 3", run.s, "Boom_Body@3")
	r4 := run.round(stAskWindows, stWindows(f3))
	stSettledIs(t, "round 4", run.s, "Track_L 2 holds", "Track_R 2 holds", "Boom_Body 3 holds")
	if se := run.s.Settled[2]; se.Settled.Dims[0] != 2.4 || se.Rejected == nil || se.Rejected.Dims[0] != 2.6 || se.Request != "the boom is still too long" {
		t.Errorf("settled again as %+v", se)
	}
	if !slices.Equal(r4.Settled, []string{"Boom_Body"}) {
		t.Errorf("round 4 settled %v", r4.Settled)
	}

	// Named in passing and left as it was: still settled, and round 5 says so.
	f5 := stEdit(run.last(), "Arm_Body", stSize(0, 2.4))
	r5 := run.round(stAsk{words: "make the arm as long as the boom", parts: []string{"Arm_Body", "Boom_Body"}}, f5)
	if len(r5.Unsettled) != 0 {
		t.Errorf("a settled part named and left as it was was unsettled: %v", r5.Unsettled)
	}
	if !slices.Equal(r5.Open, []string{`Boom_Body: asked in round 5 ("make the arm as long as the boom"), not changed; it's still settled since round 3`}) {
		t.Errorf("round 5's open: %q", r5.Open)
	}
	stSettledIs(t, "round 5", run.s, "Track_L 2 holds", "Track_R 2 holds", "Boom_Body 3 holds", "Cab_Window_L 4 holds", "Cab_Window_R 4 holds")
	// So a later round that changes it unasked is caught.
	f6 := stEdit(f5, "Boom_Body", stSize(0, 2.6))
	stBrokenIs(t, "round 6", run.round(stAsk{words: "the blade", parts: []string{"Blade"}}, f6), "Boom_Body 3 back")

	// Broken, then named by the person: free, and as it is now it's the fix waiting.
	r7 := run.round(stAsk{words: "the boom is fine like that", parts: []string{"Boom_Body"}}, f6)
	if len(r7.Broken) != 0 || !slices.Equal(r7.Unsettled, []string{"Boom_Body"}) {
		t.Errorf("round 7: broken %v, unsettled %v", r7.Broken, r7.Unsettled)
	}
	run.round(stAsk{words: "the counterweight", parts: []string{"Counterweight"}}, f6)
	se := run.s.Settled[len(run.s.Settled)-1]
	if se.Part != "Boom_Body" || se.Since != 7 || se.Settled.Dims[0] != 2.6 || se.Rejected == nil || se.Rejected.Dims[0] != 2.4 ||
		se.Request != "the boom is fine like that" {
		t.Errorf("the boom settled again as %+v", se)
	}
}

func TestASettledPartThatMovedWithItsParentHolds(t *testing.T) {
	run := stStart(t, stExcavator())
	at := stPartOf(run.last(), "Bucket").Loc
	run.round(stAsk{words: "the bucket faces the wrong way", parts: []string{"Bucket"}}, stEdit(run.last(), "Bucket", stTurn(stQuat(2, 180), at)))
	run.round(stAsk{words: "make the blade wider", parts: []string{"Blade"}}, stEdit(run.last(), "Blade", stSize(1, 2.3)))
	stSettledIs(t, "round 2", run.s, "Bucket 1 holds")

	// The arm is raised: the bucket, hanging from it, turns and moves with it.
	pivot := stPartOf(run.last(), "Arm_Body").Loc
	raise := stTurn(stQuat(1, -15), pivot)
	f3 := stEdit(stEdit(run.last(), "Arm_Body", raise), "Bucket", raise)
	r3 := run.round(stAsk{words: "raise the arm", parts: []string{"Arm_Body"}, followed: map[string]string{"Bucket": "Arm_Body"}}, f3)
	stBrokenIs(t, "round 3", r3)
	if got := vmcPartChanges(run.s.Settled[0].Settled, stPartOf(f3, "Bucket"), vmcSceneScale(f3), "m"); len(got) != 0 {
		t.Errorf("the bucket's settled state didn't move with the arm: %+v", got)
	}
	for _, c := range r3.Changes {
		if c.Part == "Bucket" && c.Settled != 0 {
			t.Errorf("moving with the arm is marked as a settled part's change: %+v", c)
		}
	}
	// And it compares with where it is now in the rounds after.
	stBrokenIs(t, "round 4", run.round(stAskTracks, stTracks(f3)))

	// Moved on its own as well (the comparison doesn't call that following), it's broken, and only its own
	// move counts. (The arm moved unasked: asked about, the bucket's move would be one made with it.)
	f5 := stEdit(stEdit(run.last(), "Arm_Body", stShift([3]float64{0.5, 0, 0})), "Bucket", stShift([3]float64{0.5, 0.2, 0}))
	r5 := run.round(stAsk{words: "the blade is too narrow", parts: []string{"Blade"}}, f5)
	stBrokenIs(t, "round 5", r5, "Bucket 1", "Arm_Body 3")
	if r5.Broken[0].Change != "moved 0.20 m along +Y" {
		t.Errorf("the bucket's own move reads %q", r5.Broken[0].Change)
	}

	// Moved with its parent, but resized on its own: the resize is its own change.
	run = stStart(t, stExcavator())
	run.round(stAsk{words: "the bucket faces the wrong way", parts: []string{"Bucket"}}, stEdit(run.last(), "Bucket", stTurn(stQuat(2, 180), at)))
	run.round(stAskBoom, stBoomShorter(run.last()))
	f3 = stEdit(stEdit(run.last(), "Arm_Body", stShift([3]float64{0.5, 0, 0})), "Bucket", stShift([3]float64{0.5, 0, 0}), stSize(0, 1.0))
	r3 = run.round(stAsk{words: "the blade", parts: []string{"Blade"}, followed: map[string]string{"Bucket": "Arm_Body"},
		changes: []VMCChange{{Part: "Bucket", Kind: "resized", Words: "X size 0.80 to 1.00 m"}}}, f3)
	stBrokenIs(t, "followed and resized", r3, "Bucket 1")
	if r3.Broken[0].Change != "resized: X size 0.80 to 1.00 m" {
		t.Errorf("followed and resized, the bucket's break reads %q", r3.Broken[0].Change)
	}

	// Said both ways (a followed line and a move of its own), the same.
	run = stStart(t, stExcavator())
	run.round(stAsk{words: "the bucket faces the wrong way", parts: []string{"Bucket"}}, stEdit(run.last(), "Bucket", stTurn(stQuat(2, 180), at)))
	run.round(stAskBoom, stBoomShorter(run.last()))
	f3 = stEdit(stEdit(run.last(), "Arm_Body", stShift([3]float64{0.5, 0, 0})), "Bucket", stShift([3]float64{0.5, 0.2, 0}))
	r3 = run.round(stAsk{words: "the blade", parts: []string{"Blade"}, followed: map[string]string{"Bucket": "Arm_Body"},
		changes: []VMCChange{{Part: "Bucket", Kind: "moved", Words: "moved 0.20 m along +Y"}}}, f3)
	stBrokenIs(t, "said both ways", r3, "Bucket 1")
	if r3.Broken[0].Change != "moved 0.20 m along +Y" {
		t.Errorf("said both ways, the bucket's move reads %q", r3.Broken[0].Change)
	}

	// A part that moved while the part it hangs from stayed put moved on its own: broken.
	run = stStart(t, stExcavator())
	run.round(stAsk{words: "the bucket faces the wrong way", parts: []string{"Bucket"}}, stEdit(run.last(), "Bucket", stTurn(stQuat(2, 180), at)))
	run.round(stAskBoom, stBoomShorter(run.last()))
	stBrokenIs(t, "the bucket alone", run.round(stAskTracks, stEdit(stTracks(run.last()), "Bucket", stShift([3]float64{0, 0, 0.3}))), "Bucket 1")
}

func TestAPartSettledByHandHoldsUntilUnsettledByHand(t *testing.T) {
	run := stStart(t, stExcavator())
	if err := vmcSettleHand(&run.s, "Counterweight", 0, run.last(), "", 0, 0, "it's right as it is"); err != nil {
		t.Fatal(err)
	}
	stSettledIs(t, "settled by hand", run.s, "Counterweight 0 holds")
	if se := run.s.Settled[0]; se.By != "hand" || se.Request != "it's right as it is" || se.Rejected != nil {
		t.Errorf("settled by hand as %+v", se)
	}

	// A request that names it doesn't free it: changed on request, it's broken, and the round says why.
	f1 := stEdit(run.last(), "Counterweight", stSize(1, 1.8))
	r1 := run.round(stAsk{words: "the counterweight is too wide", parts: []string{"Counterweight"}}, f1)
	stBrokenIs(t, "round 1", r1, "Counterweight 0")
	if len(r1.Unsettled) != 0 || len(run.s.Candidates) != 0 {
		t.Errorf("a part settled by hand was freed by a request: unsettled %v, waiting %+v", r1.Unsettled, run.s.Candidates)
	}
	if !stHasNote(r1, "it was settled by hand (round 0), so the request didn't free it") {
		t.Errorf("round 1 doesn't say why: %q", r1.Notes)
	}
	// Named and left as it is, round 2 says it's settled by hand.
	r2 := run.round(stAsk{words: "the counterweight still", parts: []string{"Counterweight"}}, f1)
	if !slices.Equal(r2.Open, []string{`Counterweight: asked in round 2 ("the counterweight still"), not changed; it was settled by hand in round 0, so it stays as it is until it's unsettled`}) {
		t.Errorf("round 2's open: %q", r2.Open)
	}

	// Settled by hand again, as it is now: it holds, and replaces the one before.
	if err := vmcSettleHand(&run.s, "Counterweight", 2, f1, "", 0, 0, ""); err != nil {
		t.Fatal(err)
	}
	stSettledIs(t, "settled again", run.s, "Counterweight 2 holds")
	if run.s.Settled[0].Request != "settled by hand" {
		t.Errorf("with no words it's %q", run.s.Settled[0].Request)
	}

	// Unsettled by hand, it's free.
	if err := vmcUnsettleHand(&run.s, "Counterweight"); err != nil {
		t.Fatal(err)
	}
	r3 := run.round(stAskWindows, stEdit(stWindows(f1), "Counterweight", stSize(1, 1.6)))
	stBrokenIs(t, "round 3", r3)
	stSettledIs(t, "round 3", run.s)

	// Settling by hand is the person deciding: a fix of the part waiting, or a request about it still open,
	// goes (a value takes only the open request: a fix can still settle the rest of the part).
	run = stStart(t, stExcavator())
	run.round(stAsk{words: "the boom is too long and the counterweight too round", parts: []string{"Boom_Body", "Counterweight"}}, stBoomShorter(run.last()))
	stWaitingIs(t, "before", run.s, "Boom_Body@1", "Counterweight?1")
	if err := vmcSettleHand(&run.s, "Counterweight", 1, run.last(), "dims.y", 2, 0.01, ""); err != nil {
		t.Fatal(err)
	}
	if err := vmcSettleHand(&run.s, "Boom_Body", 1, run.last(), "dims.x", 2.6, 0.01, ""); err != nil {
		t.Fatal(err)
	}
	stWaitingIs(t, "values settled by hand", run.s, "Boom_Body@1")
	if err := vmcSettleHand(&run.s, "Boom_Body", 1, run.last(), "", 0, 0, ""); err != nil {
		t.Fatal(err)
	}
	stWaitingIs(t, "the part settled by hand", run.s)
}

func TestAValueSettledByHandBreaksPastItsTolerance(t *testing.T) {
	run := stStart(t, stExcavator())
	if err := vmcSettleHand(&run.s, "Track_L", 0, run.last(), "dims.x", 3.5, 0.02, "spec: 3.5 m on the ground"); err != nil {
		t.Fatal(err)
	}
	stSettledIs(t, "settled by hand", run.s, "Track_L.dims.x 0 holds")
	length := func(f VMCFacts, x float64) VMCFacts { return stEdit(f, "Track_L", stSize(0, x)) }
	ask := stAsk{words: "the tracks", parts: []string{"Track_L"}}

	stBrokenIs(t, "within its tolerance", run.round(ask, length(run.last(), 3.51)))
	r2 := run.round(ask, length(run.last(), 3.55))
	stBrokenIs(t, "past its tolerance", r2, "Track_L 0")
	if r2.Broken[0].Change != "X size now 3.55 m (settled at 3.50 m, within 0.02 m)" {
		t.Errorf("the break says %q", r2.Broken[0].Change)
	}
	r3 := run.round(ask, length(run.last(), 3.49))
	stBrokenIs(t, "back within it", r3)
	if !stHasNote(r3, "Track_L's X size holds again: it's back within what was settled in round 0.") {
		t.Errorf("round 3 doesn't say it holds again: %q", r3.Notes)
	}

	// Within 0 still allows a measuring's noise (1 mm), and no more.
	if err := vmcSettleHand(&run.s, "Track_R", 3, run.last(), "dims.x", 3.5, 0, ""); err != nil {
		t.Fatal(err)
	}
	stBrokenIs(t, "within its noise", run.round(stAsk{words: "the right track"}, stEdit(run.last(), "Track_R", stSize(0, 3.5004))))
	r5 := run.round(stAsk{words: "the right track again"}, stEdit(run.last(), "Track_R", stSize(0, 3.502)))
	if len(r5.Broken) != 1 || r5.Broken[0].Change != "X size now 3.502 m (settled at 3.500 m, within 0.001 m)" {
		t.Errorf("past its noise: %+v", r5.Broken)
	}

	// A value that doesn't hold when it's settled is settled broken: the person's number to meet.
	if err := vmcSettleHand(&run.s, "Boom_Body", 5, run.last(), "box.max.z", 3.0, 0.05, "the boom's top at 3 m"); err != nil {
		t.Fatal(err)
	}
	se := run.s.Settled[len(run.s.Settled)-1]
	if se.State != "broken" || se.BrokenIn != 5 {
		t.Errorf("a value settled where it doesn't hold reads %+v", se)
	}
	// (The right track, broken in round 5, is still broken: nothing put it back.)
	r6 := run.round(stAsk{words: "the blade"}, run.last())
	stBrokenIs(t, "round 6", r6, "Track_R 3", "Boom_Body 5")
	if r6.Broken[1].Change != "highest Z now 2.45 m (settled at 3.00 m, within 0.05 m)" {
		t.Errorf("the boom's top: %+v", r6.Broken)
	}
	// Settling a key again replaces it.
	if err := vmcSettleHand(&run.s, "Boom_Body", 6, run.last(), "box.max.z", 2.45, 0.05, ""); err != nil {
		t.Fatal(err)
	}
	if got := len(slices.DeleteFunc(slices.Clone(run.s.Settled), func(s VMCSettled) bool { return s.Part != "Boom_Body" })); got != 1 {
		t.Errorf("the boom has %d settlements after settling its key again", got)
	}
}

func TestAnAngleSettledByHandIsReadAsBlenderShowsIt(t *testing.T) {
	// Blender's XYZ Euler: turned about X, then Y, then Z (q = z y x).
	q := stQuat(2, 30).mul(stQuat(1, 20)).mul(stQuat(0, 10))
	if e := q.euler(); math.Abs(e[0]-10) > 1e-9 || math.Abs(e[1]-20) > 1e-9 || math.Abs(e[2]-30) > 1e-9 {
		t.Errorf("x 10 y 20 z 30 reads %v", e)
	}
	if e := stQuat(2, 90).euler(); math.Abs(e[2]-90) > 1e-9 || math.Abs(e[0])+math.Abs(e[1]) > 1e-9 {
		t.Errorf("90 about Z reads %v", e)
	}
	// 120° about Y is also 180, 60, 180: Blender shows the smaller.
	if e := stQuat(1, 120).euler(); math.Abs(e[1]-120) > 1e-9 || math.Abs(e[0])+math.Abs(e[2]) > 1e-9 {
		t.Errorf("120 about Y reads %v", e)
	}

	f := stEdit(stExcavator(), "Bucket", stFacing(stQuat(2, 90)))
	var s VMCSettledFile
	if err := vmcSettleHand(&s, "Bucket", 0, f, "angle.z", 90, 1, "teeth forward"); err != nil {
		t.Fatal(err)
	}
	check := func(deg float64) (bool, string) {
		g := stEdit(f, "Bucket", stFacing(stQuat(2, deg)))
		holds, change, _ := vmcCheckSettled(s.Settled[0], vmcStParts(g.Parts), vmcSceneScale(g), "m")
		return holds, change
	}
	if holds, _ := check(90.4); !holds {
		t.Error("90.4° isn't within 1° of 90°")
	}
	if holds, change := check(92); holds || change != "Z angle now 92.0° (settled at 90.0°, within 1.0°)" {
		t.Errorf("92°: holds %v, %q", holds, change)
	}
	// 180° and -179.5° are half a degree apart.
	s.Settled[0].Want = 180
	if holds, _ := check(-179.5); !holds {
		t.Error("-179.5° isn't within 1° of 180°")
	}
}

func TestARemovalSettlesAndThePartComingBackBreaksIt(t *testing.T) {
	run := stStart(t, stExcavator())
	blade := stPartOf(run.last(), "Blade")
	without := stRemove(run.last(), "Blade")
	run.round(stAsk{words: "take the blade off", parts: []string{"Blade"}}, without)
	stWaitingIs(t, "round 1", run.s, "Blade@1")
	if c := run.s.Candidates[0]; c.After.Render || c.After.Box != ([2][3]float64{}) || !vmcSettleAbsent(c.After) || c.Before.Geo != "geo-Blade" {
		t.Errorf("the removal waits as %+v", c)
	}
	run.round(stAskWindows, stWindows(without))
	stSettledIs(t, "round 2", run.s, "Blade 1 holds")

	r3 := run.round(stAskTracks, stAdd(stTracks(run.last()), blade))
	stBrokenIs(t, "round 3", r3, "Blade 1 back")
	if r3.Broken[0].Change != "back after it was removed in round 1" {
		t.Errorf("the break says %q", r3.Broken[0].Change)
	}
	// Hidden is as good as gone; taken away again it holds again.
	hidden := stEdit(run.last(), "Blade", func(p *VMCPart) { p.Render = false })
	stBrokenIs(t, "hidden", run.round(stAsk{words: "the cab"}, hidden))
	r5 := run.round(stAsk{words: "the cab again"}, stRemove(hidden, "Blade"))
	stBrokenIs(t, "gone again", r5)

	// A settled part that's gone is broken: "removed".
	run = stBoomSettled(t)
	r := run.round(stAskWindows, stRemove(stWindows(run.last()), "Boom_Body"))
	stBrokenIs(t, "the boom gone", r, "Boom_Body 1")
	if r.Broken[0].Change != "removed" {
		t.Errorf("the boom gone says %q", r.Broken[0].Change)
	}
}

func TestASettledPartRenamedKeepsItsSettlement(t *testing.T) {
	run := stBoomSettled(t)
	renamed := stEdit(stWindows(run.last()), "Boom_Body", func(p *VMCPart) { p.Name = "Main_Boom" })
	r3 := run.round(stAsk{words: "make the cab windows shorter", parts: []string{"Cab_Window_L", "Cab_Window_R"},
		renamed: map[string]string{"Boom_Body": "Main_Boom"}}, renamed)
	stBrokenIs(t, "renamed", r3)
	stSettledIs(t, "renamed", run.s, "Main_Boom 1 holds", "Track_L 2 holds", "Track_R 2 holds")
	if se := run.s.Settled[0]; se.Settled.Name != "Main_Boom" || se.Rejected.Name != "Main_Boom" {
		t.Errorf("the settled states keep the old name: %+v", se)
	}
	r4 := run.round(stAsk{words: "the blade"}, stEdit(run.last(), "Main_Boom", stSize(0, 2.9)))
	stBrokenIs(t, "changed under its new name", r4, "Main_Boom 1 back")

	// A fix waiting, renamed, is accepted under its new name; the words say the old name only.
	run = stStart(t, stExcavator())
	run.round(stAsk{words: "the arm is too short", parts: []string{"Arm_Body"}}, stEdit(run.last(), "Arm_Body", stSize(0, 2.2)))
	f2 := stEdit(stEdit(run.last(), "Blade", stSize(1, 2.3)), "Arm_Body", func(p *VMCPart) { p.Name = "Stick" })
	run.round(stAsk{words: "make the blade wider", parts: []string{"Blade"},
		changes: []VMCChange{{Part: "Stick", Kind: "renamed", Words: "renamed from Arm_Body"}}}, f2)
	stSettledIs(t, "the arm renamed", run.s, "Stick 1 holds")
}

func TestARoundWithNoRequestAcceptsNothingAndBreaksAsUsual(t *testing.T) {
	run := stStart(t, stExcavator())
	run.round(stAskBoom, stBoomShorter(run.last()))
	if err := vmcSettleHand(&run.s, "Counterweight", 1, run.last(), "", 0, 0, ""); err != nil {
		t.Fatal(err)
	}
	// A forced snap, nothing asked: the counterweight was moved (broken) and the boom changed again (it
	// waits as it is now: no one said yes).
	f2 := stEdit(stEdit(run.last(), "Counterweight", stShift([3]float64{-0.2, 0, 0})), "Boom_Body", stSize(0, 2.5))
	r2 := run.round(stAsk{}, f2)
	stBrokenIs(t, "round 2", r2, "Counterweight 1")
	stSettledIs(t, "round 2", run.s, "Counterweight 1 broken")
	stWaitingIs(t, "round 2", run.s, "Boom_Body@2")
	if len(r2.Settled) != 0 {
		t.Errorf("a round with no request accepted %v", r2.Settled)
	}
	r3 := run.round(stAsk{words: "the blade", parts: []string{"Blade"}}, f2)
	stSettledIs(t, "round 3", run.s, "Counterweight 1 broken", "Boom_Body 2 holds")
	if se := run.s.Settled[1]; se.Settled.Dims[0] != 2.5 || se.Rejected.Dims[0] != 2.9 || se.Request != "the boom is too long" {
		t.Errorf("the boom settled as %+v", se)
	}
	if !slices.Equal(r3.Open, []string{`Blade: asked in round 3 ("the blade"), not changed yet`}) {
		t.Errorf("round 3's open: %q", r3.Open)
	}
}

func TestARequestThatNamesNoPartAcceptsTheFixesItDidntChange(t *testing.T) {
	run := stStart(t, stExcavator())
	f1 := stEdit(stBoomShorter(run.last()), "Cab_Window_L", stSize(2, 0.5))
	run.round(stAsk{words: "the boom is too long and the left window too tall", parts: []string{"Boom_Body", "Cab_Window_L"}}, f1)
	// "a bit shorter still": it meant the boom, which changed again; the window, untouched, is accepted.
	f2 := stEdit(f1, "Boom_Body", stSize(0, 2.5))
	r2 := run.round(stAsk{words: "make it a bit shorter still"}, f2)
	stBrokenIs(t, "round 2", r2)
	stSettledIs(t, "round 2", run.s, "Cab_Window_L 1 holds")
	stWaitingIs(t, "round 2", run.s, "Boom_Body@2")
	run.round(stAsk{words: "now the blade", parts: []string{"Blade"}}, stEdit(f2, "Blade", stSize(1, 2.3)))
	stSettledIs(t, "round 3", run.s, "Cab_Window_L 1 holds", "Boom_Body 2 holds")
	if se := run.s.Settled[1]; se.Settled.Dims[0] != 2.5 || se.Rejected.Dims[0] != 2.9 {
		t.Errorf("the boom settled as %+v", se)
	}
}

func TestMarkupThatLandedOnNoPartAcceptsNothing(t *testing.T) {
	run := stStart(t, stExcavator())
	run.round(stAskBoom, stBoomShorter(run.last()))
	r2 := run.round(stAsk{markup: true}, run.last())
	stWaitingIs(t, "round 2", run.s, "Boom_Body@1")
	if len(r2.Settled) != 0 || !stHasNote(r2, "Your markup didn't land on any part, so nothing was accepted this round") {
		t.Errorf("markup on no part: settled %v, notes %q", r2.Settled, r2.Notes)
	}
	// With words naming the windows too: the windows are this round's, the boom still waits.
	run.round(stAsk{words: "and the windows", parts: []string{"Cab_Window_L"}, markup: true, by: "words"}, stEdit(run.last(), "Cab_Window_L", stSize(2, 0.5)))
	stWaitingIs(t, "round 3", run.s, "Boom_Body@1", "Cab_Window_L@3")
	// Markup that named a part says yes to the rest.
	run.round(stAsk{words: "and this", parts: []string{"Blade"}, markup: true}, stEdit(run.last(), "Blade", stSize(1, 2.3)))
	stSettledIs(t, "round 4", run.s, "Boom_Body 1 holds", "Cab_Window_L 3 holds")
	if run.s.Candidates[0].Request != "and this (and your markup)" {
		t.Errorf("the blade's request is %q", run.s.Candidates[0].Request)
	}
}

func TestAPartAskedAboutThatDidntChangeStaysOpen(t *testing.T) {
	run := stStart(t, stExcavator())
	r1 := run.round(stAsk{words: "the counterweight is too round", parts: []string{"Counterweight"}}, run.last())
	if !slices.Equal(r1.Open, []string{`Counterweight: asked in round 1 ("the counterweight is too round"), not changed yet`}) {
		t.Errorf("round 1's open: %q", r1.Open)
	}
	stWaitingIs(t, "round 1", run.s, "Counterweight?1")

	// Asked about something else, it's let go: the person moved on (a part named in passing mustn't wait,
	// round after round, for a change to call its fix).
	r2 := run.round(stAsk{words: "make the blade wider", parts: []string{"Blade"}}, stEdit(run.last(), "Blade", stSize(1, 2.3)))
	if len(r2.Open) != 0 {
		t.Errorf("round 2's open: %q", r2.Open)
	}
	stWaitingIs(t, "round 2", run.s, "Blade@2")

	// Changed in a later round that didn't ask for it: not its fix, and it never settles by itself.
	f3 := stEdit(stEdit(run.last(), "Cab", stSize(2, 1.5)), "Counterweight", stPaint("dark"))
	r3 := run.round(stAsk{words: "make the cab taller", parts: []string{"Cab"}}, f3)
	if len(r3.Open) != 0 || stHasNote(r3, "Counterweight changed") {
		t.Errorf("round 3: open %q, notes %q", r3.Open, r3.Notes)
	}
	stWaitingIs(t, "round 3", run.s, "Cab@3")
	stSettledIs(t, "round 3", run.s, "Blade 2 holds")
	run.round(stAsk{words: "the windows", parts: []string{"Cab_Window_L"}}, f3)
	stSettledIs(t, "round 4", run.s, "Blade 2 holds", "Cab 3 holds")

	// A part that isn't there yet, then is.
	run = stStart(t, stExcavator())
	r1 = run.round(stAsk{words: "add a ladder to the cab", parts: []string{"Ladder"}}, run.last())
	if !slices.Equal(r1.Open, []string{`Ladder: asked in round 1 ("add a ladder to the cab"), not there yet`}) {
		t.Errorf("a part that isn't there: %q", r1.Open)
	}
	run.round(stAsk{words: "the blade"}, stAdd(run.last(), stPart("Ladder", "Cab", [3]float64{-0.9, 0.5, 1.2}, [3]float64{0.1, 0.4, 1.6})))
	stWaitingIs(t, "the ladder added", run.s, "Ladder@2")
	if c := run.s.Candidates[0]; !vmcSettleAbsent(c.Before) {
		t.Errorf("the ladder's before isn't 'not there': %+v", c.Before)
	}
	run.round(stAsk{words: "thanks"}, run.last())
	stSettledIs(t, "the ladder", run.s, "Ladder 2 holds")

	// Asked about, it only moved with the part it hangs from.
	run = stStart(t, stExcavator())
	pivot := stPartOf(run.last(), "Arm_Body").Loc
	raise := stTurn(stQuat(1, -10), pivot)
	r1 = run.round(stAsk{words: "the bucket should be higher", parts: []string{"Bucket"}, followed: map[string]string{"Bucket": "Arm_Body"}},
		stEdit(stEdit(run.last(), "Arm_Body", raise), "Bucket", raise))
	if !slices.Equal(r1.Open, []string{`Bucket: asked in round 1 ("the bucket should be higher"), only moved with Arm_Body`}) {
		t.Errorf("only moved with its parent: %q", r1.Open)
	}
}

func TestSettlingByHandRefusesWhatItCantKeep(t *testing.T) {
	f := stExcavator()
	var s VMCSettledFile
	for _, c := range []struct {
		part, key, says string
		want, tol       float64
	}{
		{"", "", "give the part", 0, 0},
		{"Boom", "", `no part called "Boom" in round 4 (Boom_Body)`, 0, 0},
		{"boom_body", "", "did you mean Boom_Body?", 0, 0},
		{"Boom_Body", "dims.w", `no value called "dims.w"`, 1, 0},
		{"Boom_Body", "size", `no value called "size"`, 1, 0},
		{"Boom_Body", "dims.x", "isn't a number", math.NaN(), 0},
		{"Boom_Body", "dims.x", "isn't a number", math.Inf(1), 0},
		{"Boom_Body", "dims.x", "isn't a number", 2.6, math.Inf(-1)},
		{"Boom_Body", "dims.x", "isn't a number", 2.6, math.NaN()},
		{"Boom_Body", "dims.x", "can't be below 0", 2.6, -0.1},
		{"Boom_Body", "", "need a key", 2.6, 0},
		{"Boom_Body", "", "need a key", 0, 0.1},
	} {
		err := vmcSettleHand(&s, c.part, 4, f, c.key, c.want, c.tol, "")
		if err == nil || !strings.Contains(err.Error(), c.says) {
			t.Errorf("settling %q %q %v %v: %v, want it to say %q", c.part, c.key, c.want, c.tol, err, c.says)
		}
	}
	if len(s.Settled)+len(s.Candidates) != 0 {
		t.Errorf("a refused settlement left %+v", s)
	}
	// A key written in capitals is read.
	if err := vmcSettleHand(&s, " Boom_Body ", 4, f, " DIMS.X ", 2.9, 0.01, ""); err != nil || s.Settled[0].Key != "dims.x" || s.Settled[0].Part != "Boom_Body" {
		t.Errorf("a key in capitals: %v %+v", err, s.Settled)
	}
	// Every key reads the value it names.
	p := stPartOf(f, "Boom_Body")
	for key, want := range map[string]float64{"dims.x": 2.9, "dims.z": 0.5, "box.min.x": 0.05, "box.max.y": 0.2, "loc.z": 2.2, "angle.y": 0} {
		if v, ok := vmcSettledValue(p, key); !ok || math.Abs(v-want) > 1e-9 {
			t.Errorf("%s reads %v %v, want %v", key, v, ok, want)
		}
	}
	for _, key := range vmcSettleKeys {
		if _, ok := vmcSettledValue(p, key); !ok {
			t.Errorf("%s can be settled but not read", key)
		}
	}
}

func TestUnsettlingByHandFreesThePart(t *testing.T) {
	run := stBoomSettled(t)
	if err := vmcSettleHand(&run.s, "Boom_Body", 2, run.last(), "dims.x", 2.6, 0.01, ""); err != nil {
		t.Fatal(err)
	}
	stWaitingIs(t, "before", run.s, "Track_L@2", "Track_R@2")
	// Its settlements go, the part's and its values.
	if err := vmcUnsettleHand(&run.s, "Boom_Body"); err != nil {
		t.Fatal(err)
	}
	stSettledIs(t, "unsettled", run.s)
	// A fix waiting goes too: it's free to change.
	if err := vmcUnsettleHand(&run.s, "Track_L"); err != nil {
		t.Fatal(err)
	}
	stWaitingIs(t, "unsettled", run.s, "Track_R@2")
	err := vmcUnsettleHand(&run.s, "Boom_Body")
	if err == nil || !strings.Contains(err.Error(), "Boom_Body isn't settled") {
		t.Errorf("unsettling it again: %v", err)
	}
	if err := vmcUnsettleHand(&run.s, " "); err == nil {
		t.Error("unsettling no part worked")
	}
	if r := run.round(stAskWindows, stEdit(stWindows(run.last()), "Boom_Body", stSize(0, 2.9))); len(r.Broken) != 0 {
		t.Errorf("an unsettled part broke: %+v", r.Broken)
	}
}

// A settled.json written by hand, or by another Chimera: a settlement with no state yet holds until it
// breaks, and a value under a key this Chimera can't read is never judged.
func TestASettledFileFromElsewhereIsReadAsItCanBe(t *testing.T) {
	f := stEdit(stExcavator(), "Boom_Body", stSize(0, 2.6))
	boom, _ := json.Marshal(stPartOf(f, "Boom_Body"))
	var s VMCSettledFile
	if err := json.Unmarshal([]byte(`{"settled": [
		{"part": "Boom_Body", "since": 3, "request": "the boom is too long", "by": "accepted", "settled": `+string(boom)+`},
		{"part": "Blade", "key": "volume", "want": 2, "since": 3, "request": "", "by": "hand", "settled": {"name": "Blade"}}],
		"candidates": [], "round": 3}`), &s); err != nil {
		t.Fatal(err)
	}
	prev := f
	r := VMCRound{N: 4, Base: 3, Asked: VMCAsked{Words: "the windows"}}
	s.Prev = &prev
	vmcSettleRound(&s, &r, f)
	stBrokenIs(t, "holding", r)
	stSettledIs(t, "holding", s, "Boom_Body 3 holds", "Blade.volume 3 holds")
	f = stEdit(f, "Boom_Body", stSize(0, 2.9))
	r = VMCRound{N: 5, Base: 4, Asked: VMCAsked{Words: "the cab"}}
	vmcSettleRound(&s, &r, f)
	stBrokenIs(t, "broken", r, "Boom_Body 3")
}

// ---------- the ratchet ----------

func TestTheVMCRatchetRejectsARoundThatBreaksASettlement(t *testing.T) {
	run := stBoomSettled(t)
	run.ratchet = true
	f2 := run.last()
	r3 := run.round(stAskWindows, stEdit(stWindows(f2), "Boom_Body", stSize(0, 2.9)))
	if !r3.Rejected || r3.Best || !stHasNote(r3, "Not kept by the ratchet: it broke a settled part (Boom_Body).") {
		t.Errorf("a round that broke the boom: rejected %v, best %v, notes %q", r3.Rejected, r3.Best, r3.Notes)
	}
	// What it would have done is undone: the boom holds, the tracks still wait, no windows.
	stSettledIs(t, "after the rejected round", run.s, "Boom_Body 1 holds")
	stWaitingIs(t, "after the rejected round", run.s, "Track_L@2", "Track_R@2")

	// The next round starts again from round 2's state and is compared with it.
	r4 := run.round(stAsk{words: "make the counterweight narrower", parts: []string{"Counterweight"}}, stEdit(f2, "Counterweight", stSize(1, 1.8)))
	if r4.Base != 2 || r4.Rejected || !r4.Best {
		t.Errorf("round 4: base %d, rejected %v, best %v", r4.Base, r4.Rejected, r4.Best)
	}
	stSettledIs(t, "round 4", run.s, "Boom_Body 1 holds", "Track_L 2 holds", "Track_R 2 holds")
	if got := vmcBestRound(run.rounds); got != 4 {
		t.Errorf("the best round is %d, not 4", got)
	}
}

func TestTheVMCRatchetRejectsARoundThatScoresWorseAndKeepsAnEqualOne(t *testing.T) {
	rounds := []VMCRound{{N: 0, Score: map[string]float64{"photo-014": 0.8}}, {N: 1, Score: map[string]float64{"photo-014": 0.9}}}
	for _, c := range []struct {
		score          map[string]float64
		rejected, best bool
	}{
		{map[string]float64{"photo-014": 0.95}, false, true},
		{map[string]float64{"photo-014": 0.9}, false, true},   // equal: kept, and the later is the best
		{map[string]float64{"photo-014": 0.89}, false, false}, // 0.01 below: kept
		{map[string]float64{"photo-014": 0.895}, false, false},
		{map[string]float64{"photo-014": 0.889}, true, false}, // more than 0.01 below
		{map[string]float64{"photo-014": 0.5}, true, false},
		{nil, false, false}, // no score: nothing to compare
		// "side" scored for the first time: compared on the view both have (0.93 against 0.9), not on a mean of
		// two views against a mean of one.
		{map[string]float64{"photo-014": 0.93, "side": 0.85}, false, true},
		{map[string]float64{"photo-014": 0.85, "side": 0.99}, true, false},
	} {
		cur := VMCRound{N: 2, Score: c.score}
		vmcRatchet(rounds, &cur)
		if cur.Rejected != c.rejected || cur.Best != c.best {
			t.Errorf("scored %v: rejected %v best %v, want %v %v", c.score, cur.Rejected, cur.Best, c.rejected, c.best)
		}
		if cur.Rejected && !stHasNote(cur, "Not kept by the ratchet: it scores") {
			t.Errorf("rejected for its score, it says %q", cur.Notes)
		}
	}
	// Earlier rounds' flags aren't touched.
	if rounds[1].Best || rounds[0].Rejected {
		t.Errorf("the ratchet changed earlier rounds: %+v", rounds)
	}
	// With no scores anywhere, a round that broke nothing is the best.
	plain := []VMCRound{{N: 0}, {N: 1}}
	cur := VMCRound{N: 2}
	if vmcRatchet(plain, &cur); cur.Rejected || !cur.Best {
		t.Errorf("with no scores: %+v", cur)
	}
}

func TestTheBestVMCRoundWithAndWithoutScores(t *testing.T) {
	broke := []VMCBroken{{Part: "Bucket", Since: 2}}
	plain := []VMCRound{{N: 0}, {N: 1}, {N: 2, Broken: broke}, {N: 3, Rejected: true}}
	if got := vmcBestRound(plain); got != 1 {
		t.Errorf("with no scores the best is %d, want 1: the latest kept that broke nothing", got)
	}
	if got := vmcBestRound(nil); got != -1 {
		t.Errorf("of no rounds the best is %d", got)
	}
	sc := func(m ...float64) map[string]float64 {
		out := map[string]float64{}
		for i, v := range m {
			out[fmt.Sprintf("view-%d", i)] = v
		}
		return out
	}
	scored := []VMCRound{{N: 0}, {N: 1, Score: sc(0.8, 0.9)}, {N: 2, Score: sc(0.9, 0.9)},
		{N: 3, Score: sc(0.99), Broken: broke}, {N: 4, Score: sc(0.99), Rejected: true}, {N: 5, Score: sc(0.85, 0.95)}}
	if got := vmcBestRound(scored); got != 5 {
		t.Errorf("the best is %d, want 5: as good as round 2, and later (broken and rejected rounds don't count)", got)
	}
	scored[5].Score = sc(0.85, 0.94)
	if got := vmcBestRound(scored); got != 2 {
		t.Errorf("the best is %d, want 2", got)
	}
	scored[2].Score = map[string]float64{"view-0": math.NaN()}
	if got := vmcBestRound(scored); got != 5 {
		t.Errorf("with round 2's score unreadable the best is %d, want 5", got)
	}
}

// ---------- through the command ----------

func TestASettlementByHandThroughTheCommandBreaksTheNextSnap(t *testing.T) {
	proj := vmcTestProject(t)
	l := vmcTestInit(t, proj)
	// A picture has no parts of its own: round 0's facts get one, as a renderer that measures parts writes.
	facts, err := l.Facts(0)
	if err != nil {
		t.Fatal(err)
	}
	facts.Parts = []VMCPart{{Name: "Poster_Frame", Type: "div", Box: [2][3]float64{{0, 0, 0}, {1500, 1000, 0}},
		Dims: [3]float64{1500, 1000, 0}, Render: true}}
	if err := vmcWriteJSON(l.FactsPath(0), facts); err != nil {
		t.Fatal(err)
	}

	if code, out, errOut := runVMC(t, "settle", proj, "Poster_Frame", "--why", "the frame is right"); code != 0 || !strings.Contains(out, "Poster_Frame is settled as it is now.") {
		t.Fatalf("settle: %d %q %q", code, out, errOut)
	}
	if code, out, errOut := runVMC(t, "settle", proj, "Poster_Frame", "--key", "dims.x", "--want", "1500", "--tol", "2"); code != 0 || !strings.Contains(out, "settled at 1500, within 2") {
		t.Fatalf("settle a value: %d %q %q", code, out, errOut)
	}
	for _, c := range []struct{ args []string }{
		{[]string{"Frame"}},
		{[]string{"Poster_Frame", "--key", "size.x", "--want", "1"}},
		{[]string{"Poster_Frame", "--key", "dims.x", "--want", "NaN"}},
		{[]string{"Poster_Frame", "--want", "3"}},
	} {
		if code, _, errOut := runVMC(t, append([]string{"settle", proj}, c.args...)...); code != 1 || errOut == "" {
			t.Errorf("settle %v exited %d: %q", c.args, code, errOut)
		}
	}
	o, err := OpenVMC(proj, "")
	if err != nil {
		t.Fatal(err)
	}
	stSettledIs(t, "settled.json", o.Settled, "Poster_Frame 0 holds", "Poster_Frame.dims.x 0 holds")

	// The next round's picture has no such part: both are broken, and the snap says so.
	vmcRepaint(t, proj, vmcBlue, 300)
	code, _, errOut := runVMC(t, "snap", proj)
	if code != 3 || !strings.Contains(errOut, `BROKEN: Poster_Frame removed (settled at x 0 to 1500 px, y 0 to 1000 px), unasked. It was settled in round 0 ("the frame is right").`) {
		t.Fatalf("the snap exited %d and said %q", code, errOut)
	}
	r1, _ := l.Round(1)
	stBrokenIs(t, "round 1", r1, "Poster_Frame 0", "Poster_Frame 0")

	if _, out, _ := runVMC(t, "brief", proj); !strings.Contains(out, "BROKEN: Poster_Frame removed") {
		t.Errorf("the brief of round 1: %q", out)
	}
	if code, _, errOut := runVMC(t, "snap", proj); code != 3 || !strings.Contains(errOut, "BROKEN: Poster_Frame removed") {
		t.Errorf("a snap with nothing changed, still broken: %d %q", code, errOut)
	}
	if code, out, _ := runVMC(t, "unsettle", proj, "Poster_Frame"); code != 0 || !strings.Contains(out, "Poster_Frame isn't settled any more.") {
		t.Errorf("unsettle: %d %q", code, out)
	}
	// Unsettled, it's free to change: nothing asks for it to be put back any more, though round 1 broke it.
	if _, out, _ := runVMC(t, "brief", proj); strings.Contains(out, "BROKEN") || strings.Contains(out, "put it back") || !strings.Contains(out, "Nothing is settled yet.") {
		t.Errorf("the brief once it's unsettled: %q", out)
	}
	if code, out, errOut := runVMC(t, "snap", proj); code != 0 || strings.Contains(out+errOut, "BROKEN") || !strings.Contains(out, "Nothing changed since round 1") {
		t.Errorf("a snap with nothing changed once it's unsettled: %d %q %q", code, out, errOut)
	}
	if r1, _ := l.Round(1); len(r1.Broken) != 2 {
		t.Errorf("round 1's own record: %+v", r1.Broken)
	}
	if code, _, errOut := runVMC(t, "unsettle", proj, "Poster_Frame"); code != 1 || !strings.Contains(errOut, "isn't settled") {
		t.Errorf("unsettling it again: %d %q", code, errOut)
	}
	if code, _, errOut := runVMC(t, "snap", proj, "--force"); code != 0 {
		t.Errorf("with nothing settled the snap exited %d: %q", code, errOut)
	}
	if b, err := os.ReadFile(filepath.Join(l.Dir, "settled.json")); err != nil || !strings.Contains(string(b), `"settled": []`) {
		t.Errorf("settled.json after unsettling: %s %v", b, err)
	}
}

func TestWhatWasBrokenIsAskedForOnlyWhileItsSettled(t *testing.T) {
	broken := []VMCBroken{{Part: "Cab", Since: 1}, {Part: "Cab", Since: 1, Key: "dims.x"}, {Part: "Boom", Since: 2}, {Part: "Stick", Since: 1}}
	settled := []VMCSettled{{Part: "Cab", Since: 1, State: "broken"}, {Part: "Boom", Since: 4, State: "holds"}} // the boom settled again as it is now
	got := vmcStillSettled(broken, settled)
	if len(got) != 2 || got[0].Part != "Cab" || got[1].Key != "dims.x" {
		t.Errorf("%+v", got)
	}
	if got := vmcStillSettled(broken, nil); len(got) != 0 {
		t.Errorf("nothing settled: %+v", got)
	}
}

// SettleByHand takes the ledger's lock and saves settled.json.
func TestSettlingByHandThroughTheLedgerIsSaved(t *testing.T) {
	proj := vmcTestProject(t)
	l := vmcTestInit(t, proj)
	facts, _ := l.Facts(0)
	facts.Parts = []VMCPart{{Name: "Poster_Frame", Type: "div", Dims: [3]float64{1500, 1000, 0}, Render: true}}
	if err := vmcWriteJSON(l.FactsPath(0), facts); err != nil {
		t.Fatal(err)
	}
	if err := l.SettleByHand(context.Background(), "Poster_Frame", "dims.y", 1000, 0, "the height is right"); err != nil {
		t.Fatal(err)
	}
	o, _ := OpenVMC(proj, "")
	stSettledIs(t, "saved", o.Settled, "Poster_Frame.dims.y 0 holds")
	if err := l.Unsettle(context.Background(), "Poster_Frame"); err != nil {
		t.Fatal(err)
	}
	o, _ = OpenVMC(proj, "")
	stSettledIs(t, "unsettled", o.Settled)
}

// ---------- the request kept with a fix ----------

func TestALongRequestKeepsTheSentenceThatNamesThePart(t *testing.T) {
	long := "Thanks, that's much closer to the photo. The lighting looks right and I like the colour of the paint a lot, " +
		"it reads as the real thing now.\nThe boom is still too long though, it should end just past the tracks. " +
		"Leave the cab as it is for now, we'll get to the windows later on when the rest is done."
	run := stStart(t, stExcavator())
	run.round(stAsk{words: long, parts: []string{"Boom_Body"}}, stBoomShorter(run.last()))
	if got := run.s.Candidates[0].Request; got != "The boom is still too long though, it should end just past the tracks." {
		t.Errorf("the boom's request is %q", got)
	}
	// A part the long words don't name came from the markup.
	at := stPartOf(run.last(), "Bucket").Loc
	run.round(stAsk{words: long, parts: []string{"Bucket"}, markup: true}, stEdit(run.last(), "Bucket", stTurn(stQuat(2, 180), at)))
	if got := run.s.Candidates[0].Request; got != "your markup" {
		t.Errorf("the bucket's request is %q", got)
	}
	// Named by hand with no words.
	run.round(stAsk{parts: []string{"Blade"}, by: "hand"}, stEdit(run.last(), "Blade", stSize(1, 2.3)))
	if got := run.s.Candidates[0].Request; got != "asked by name" {
		t.Errorf("the blade's request is %q", got)
	}
	// Long words that name none of it: their start, on one line, plain ASCII.
	words := strings.Repeat("Please make all of it feel a lot more like the photo I sent. ", 5)
	run.round(stAsk{words: words, parts: []string{"Counterweight"}}, stEdit(run.last(), "Counterweight", stSize(1, 1.8)))
	got := run.s.Candidates[0].Request
	if len(got) > vmcRequestMax || !strings.HasPrefix(got, "Please make all of it") || !strings.HasSuffix(got, "...") || strings.ContainsAny(got, "\n…") {
		t.Errorf("cut, the request is %q", got)
	}
	if got := vmcStNameWords("Cab.Window_L.001"); !slices.Equal(got, []string{"cab", "window"}) {
		t.Errorf("Cab.Window_L.001's words are %v", got)
	}
	if got := vmcStNameWords("TrackLeft"); !slices.Equal(got, []string{"track", "left"}) {
		t.Errorf("TrackLeft's words are %v", got)
	}
}

// ---------- a whole project ----------

// The plan's excavator, fourteen rounds: fixes accepted, asked about again, put back after an unasked
// change broke them, a part moving with its parent, a request left open and done later, a forced round
// with no request, a value set by hand. The settled list and the breaks after every round.
func TestAMachinesFourteenRoundsSettleAndBreakAsThePersonWouldExpect(t *testing.T) {
	run := stStart(t, stExcavator())
	f := run.last()
	type L = []string
	expect := func(when string, r VMCRound, settled, broken, waiting L) {
		t.Helper()
		stSettledIs(t, when, run.s, settled...)
		stBrokenIs(t, when, r, broken...)
		stWaitingIs(t, when, run.s, waiting...)
	}
	back := [3]float64{-0.3, 0, 0}
	ahead := [3]float64{0.3, 0, 0}

	// 1: the boom is too long. Shortened; the arm and the bucket, hanging from it, move with it.
	f = stEdit(stEdit(stBoomShorter(f), "Arm_Body", stShift(back)), "Bucket", stShift(back))
	r := run.round(stAsk{words: "the boom is too long", parts: L{"Boom_Body"},
		followed: map[string]string{"Arm_Body": "Boom_Body", "Bucket": "Arm_Body"}}, f)
	expect("round 1", r, L{}, L{}, L{"Boom_Body@1"})

	// 2: the tracks. The boom wasn't named again: accepted.
	f = stTracks(f)
	r = run.round(stAskTracks, f)
	expect("round 2", r, L{"Boom_Body 1 holds"}, L{}, L{"Track_L@2", "Track_R@2"})

	// 3: the door's on the wrong side.
	f = stEdit(f, "Cab_Door_L", stShift([3]float64{0, 1.02, 0}))
	r = run.round(stAsk{words: "the cab door is on the wrong side", parts: L{"Cab_Door_L"}}, f)
	all := L{"Boom_Body 1 holds", "Track_L 2 holds", "Track_R 2 holds"}
	expect("round 3", r, all, L{}, L{"Cab_Door_L@3"})

	// 4: still not right: not accepted, fixed again.
	f = stEdit(f, "Cab_Door_L", stShift([3]float64{0, 0, 0.1}))
	r = run.round(stAsk{words: "the door's still too low", parts: L{"Cab_Door_L"}}, f)
	expect("round 4", r, all, L{}, L{"Cab_Door_L@4"})

	// 5: the bucket's teeth face the wrong way (the person's markup over the bucket).
	f = stEdit(f, "Bucket", stTurn(stQuat(2, 180), stPartOf(f, "Bucket").Loc))
	r = run.round(stAsk{words: "the bucket teeth face the wrong way", parts: L{"Bucket"}, markup: true}, f)
	all = append(all, "Cab_Door_L 4 holds")
	expect("round 5", r, all, L{}, L{"Bucket@5"})

	// 6: the cab windows.
	f = stWindows(f)
	r = run.round(stAskWindows, f)
	all = append(all, "Bucket 5 holds")
	expect("round 6", r, all, L{}, L{"Cab_Window_L@6", "Cab_Window_R@6"})

	// 7: raise the arm: the settled bucket turns and moves with it, and isn't broken.
	raise := stTurn(stQuat(1, -15), stPartOf(f, "Arm_Body").Loc)
	f = stEdit(stEdit(f, "Arm_Body", raise), "Bucket", raise)
	r = run.round(stAsk{words: "raise the arm a little", parts: L{"Arm_Body"}, followed: map[string]string{"Bucket": "Arm_Body"}}, f)
	all = append(all, "Cab_Window_L 6 holds", "Cab_Window_R 6 holds")
	expect("round 7", r, all, L{}, L{"Arm_Body@7"})

	// 8: the counterweight is too round, and nothing changes: open.
	r = run.round(stAsk{words: "the counterweight is too round", parts: L{"Counterweight"}}, f)
	all = append(all, "Arm_Body 7 holds")
	expect("round 8", r, all, L{}, L{"Counterweight?8"})
	if !slices.Equal(r.Open, L{`Counterweight: asked in round 8 ("the counterweight is too round"), not changed yet`}) {
		t.Errorf("round 8's open: %q", r.Open)
	}

	// 9: the blade; the counterweight changed too, unasked. Round 8's request was let go as the person moved
	// on, so that isn't its fix: it's said as not asked and never settles by itself.
	f = stEdit(stEdit(f, "Blade", stSize(1, 2.3)), "Counterweight", stPaint("dark"))
	r = run.round(stAsk{words: "make the blade wider", parts: L{"Blade"}}, f)
	expect("round 9", r, all, L{}, L{"Blade@9"})
	if len(r.Open) != 0 {
		t.Errorf("round 9's open: %q", r.Open)
	}

	// 10: "looks good": the blade accepted.
	r = run.round(stAsk{words: "looks good"}, f)
	all = append(all, "Blade 9 holds")
	expect("round 10", r, all, L{}, L{})

	// 11: asked about the cab, it also puts the boom back to its old length (the arm moves with it), and
	// the bucket, moving with the arm, also turns back the way it faced before round 5.
	f = stEdit(stEdit(stEdit(f, "Cab", stSize(2, 1.5)), "Boom_Body", stSize(0, 2.9)), "Arm_Body", stShift(ahead))
	f = stEdit(f, "Bucket", stShift(ahead), stFacing(stQuat(1, -15)))
	r = run.round(stAsk{words: "make the cab a bit taller", parts: L{"Cab"}, followed: map[string]string{"Arm_Body": "Boom_Body"}}, f)
	brokenAll := L{"Boom_Body 1 broken", "Track_L 2 holds", "Track_R 2 holds", "Cab_Door_L 4 holds", "Bucket 5 broken",
		"Cab_Window_L 6 holds", "Cab_Window_R 6 holds", "Arm_Body 7 holds", "Blade 9 holds"}
	expect("round 11", r, brokenAll, L{"Boom_Body 1 back", "Bucket 5 back"}, L{"Cab@11"})
	if r.Broken[0].Change != "resized: X size 2.60 to 2.90 m" || !strings.HasPrefix(r.Broken[1].Change, "turned 180°") {
		t.Errorf("round 11's breaks say %+v (the bucket's move with the arm isn't its own)", r.Broken)
	}

	// 12: put the boom back. It holds again; the bucket is still broken, still from round 11.
	f = stEdit(stEdit(stEdit(f, "Boom_Body", stSize(0, 2.6)), "Arm_Body", stShift(back)), "Bucket", stShift(back))
	r = run.round(stAsk{words: "put the boom back the way it was", parts: L{"Boom_Body"},
		followed: map[string]string{"Arm_Body": "Boom_Body", "Bucket": "Arm_Body"}}, f)
	brokenAll[0] = "Boom_Body 1 holds"
	brokenAll = append(brokenAll, "Cab 11 holds")
	expect("round 12", r, brokenAll, L{"Bucket 5 back"}, L{})
	if !stHasNote(r, "Boom_Body holds again") || !strings.HasPrefix(r.Broken[0].Change, "turned 180°") || run.s.Settled[4].BrokenIn != 11 {
		t.Errorf("round 12: notes %q, broken %+v, bucket %+v", r.Notes, r.Broken, run.s.Settled[4])
	}

	// 13: the bucket put back too, and the blade a little lower (it's settled: named and changed, it's
	// free, and its change waits).
	f = stEdit(stEdit(f, "Bucket", stFacing(stQuat(1, -15).mul(stQuat(2, 180)))), "Blade", stShift([3]float64{0, 0, -0.05}))
	r = run.round(stAsk{words: "and turn the bucket back too, and the blade a little lower", parts: L{"Bucket", "Blade"}}, f)
	settledNow := L{"Boom_Body 1 holds", "Track_L 2 holds", "Track_R 2 holds", "Cab_Door_L 4 holds", "Bucket 5 holds",
		"Cab_Window_L 6 holds", "Cab_Window_R 6 holds", "Arm_Body 7 holds", "Cab 11 holds"}
	expect("round 13", r, settledNow, L{}, L{"Blade@13"})
	if !slices.Equal(r.Unsettled, L{"Blade"}) || !stHasNote(r, "Bucket holds again") {
		t.Errorf("round 13: unsettled %v, notes %q", r.Unsettled, r.Notes)
	}

	// The person sets the left track's width by hand.
	if err := vmcSettleHand(&run.s, "Track_L", 13, f, "dims.y", 0.5, 0.01, "spec: 0.5 m shoes"); err != nil {
		t.Fatal(err)
	}

	// 14: a forced round with no request: it moved the door. Nothing accepted (the blade still waits), the
	// door broken.
	f = stEdit(f, "Cab_Door_L", stShift([3]float64{-0.2, 0, 0}))
	r = run.round(stAsk{}, f)
	settledNow[3] = "Cab_Door_L 4 broken"
	expect("round 14", r, append(settledNow, "Track_L.dims.y 13 holds"), L{"Cab_Door_L 4"}, L{"Blade@13"})
	if r.Broken[0].Change != "moved 0.20 m along -X" || r.Broken[0].Request != "the door's still too low" {
		t.Errorf("round 14's break: %+v", r.Broken)
	}
	for _, c := range r.Changes {
		if c.Part == "Cab_Door_L" && c.Settled != 4 {
			t.Errorf("the door's change doesn't say it settled in round 4: %+v", c)
		}
	}
}

// The snap's BROKEN line knows the round: a break that still stands from an earlier round says since when,
// and a settlement by hand the request named (which a request doesn't free) isn't called unasked.
func TestTheSnapSaysWhenABreakStandsAndWhenTheRequestNamedIt(t *testing.T) {
	proj := vmcTestProject(t)
	l := vmcTestInit(t, proj)
	facts, err := l.Facts(0)
	if err != nil {
		t.Fatal(err)
	}
	facts.Parts = []VMCPart{{Name: "Poster_Frame", Type: "div", Box: [2][3]float64{{0, 0, 0}, {1500, 1000, 0}},
		Dims: [3]float64{1500, 1000, 0}, Render: true}}
	if err := vmcWriteJSON(l.FactsPath(0), facts); err != nil {
		t.Fatal(err)
	}
	if code, _, errOut := runVMC(t, "settle", proj, "Poster_Frame", "--why", "the frame is right"); code != 0 {
		t.Fatalf("settle: %d %q", code, errOut)
	}
	vmcRepaint(t, proj, vmcBlue, 300)
	code, _, errOut := runVMC(t, "snap", proj, "--asked-parts", "Poster_Frame")
	if code != 3 || !strings.Contains(errOut, `BROKEN: Poster_Frame removed (settled at x 0 to 1500 px, y 0 to 1000 px). The request named it, but it was settled by hand in round 0 ("the frame is right").`) {
		t.Fatalf("the snap that named it exited %d and said %q", code, errOut)
	}
	code, out, errOut := runVMC(t, "snap", proj, "--force")
	want := `BROKEN since round 1: Poster_Frame removed (settled at x 0 to 1500 px, y 0 to 1000 px), and it isn't back yet. It was settled in round 0 ("the frame is right").`
	if code != 3 || !strings.Contains(errOut, want) || !strings.Contains(out, want) {
		t.Fatalf("the next snap exited %d and said %q, %q", code, errOut, out)
	}
	// A value settled by hand that doesn't hold now is settled broken, and the command says so.
	vmcTestPicture(t, filepath.Join(proj, "art", "poster.png"), 1500, 1000, vmcRed, 100, 100)
	facts, _ = l.Facts(2)
	facts.Parts = []VMCPart{{Name: "Poster_Frame", Type: "div", Box: [2][3]float64{{0, 0, 0}, {1500, 1000, 0}}, Dims: [3]float64{1500, 1000, 0}, Render: true}}
	if err := vmcWriteJSON(l.FactsPath(2), facts); err != nil {
		t.Fatal(err)
	}
	code, out, errOut = runVMC(t, "settle", proj, "Poster_Frame", "--key", "dims.x", "--want", "1200", "--tol", "1")
	if code != 0 || !strings.Contains(out, "It isn't within that now, so it counts as broken until it is.") {
		t.Errorf("settling a value that doesn't hold: %d %q %q", code, out, errOut)
	}
	code, out, _ = runVMC(t, "settle", proj, "Poster_Frame", "--key", "dims.y", "--want", "1000", "--tol", "1")
	if code != 0 || strings.Contains(out, "isn't within") {
		t.Errorf("settling a value that holds: %d %q", code, out)
	}
}

// A page's settled section grows when the heading inside it gets more words (its own size isn't a change of
// its own then), so it doesn't break; its own colour changing later still breaks it.
func TestASettledPageSectionGrowsWithWhatsInsideIt(t *testing.T) {
	section := VMCPart{Name: "section#hero", Type: "section", Box: [2][3]float64{{0, 100, 0}, {1440, 600, 0}},
		Dims: [3]float64{1440, 500, 0}, Loc: [3]float64{720, 350, 0}, Rot: [4]float64{1, 0, 0, 0}, Scale: [3]float64{1, 1, 1},
		Render: true, Color: "#eeeeee", Bg: "#101010", TextHash: "hero"}
	heading := VMCPart{Name: "section#hero > h1", Type: "h1", Parent: "section#hero", Box: [2][3]float64{{200, 200, 0}, {1240, 280, 0}},
		Dims: [3]float64{1040, 80, 0}, Loc: [3]float64{720, 240, 0}, Rot: [4]float64{1, 0, 0, 0}, Scale: [3]float64{1, 1, 1},
		Render: true, Color: "#ffffff", TextHash: "plan"}
	f0 := VMCFacts{Version: 1, Kind: "page", Units: "px", Views: map[string]VMCViewFacts{}, Parts: []VMCPart{section, heading}}
	run := stStart(t, f0)

	// 1: the section is made taller on request; 2: the request names nothing, so the fix settles.
	taller := func(f VMCFacts, by float64) VMCFacts {
		return stEdit(f, "section#hero", func(p *VMCPart) { p.Box[1][1] += by; p.Dims[1] += by; p.Loc[1] += by / 2 })
	}
	f1 := taller(f0, 60)
	run.round(stAsk{words: "make the hero section taller", parts: []string{"section#hero"}}, f1)
	r2 := run.round(stAsk{words: "looks good"}, f1)
	if !slices.Contains(r2.Settled, "section#hero") {
		t.Fatalf("the taller section didn't settle: %+v", run.s.Settled)
	}
	// 3: the heading's words grow to two lines on request: the heading grows 80 px, and the section with it.
	f3 := stEdit(taller(f1, 80), "section#hero > h1", func(p *VMCPart) { p.Box[1][1] += 80; p.Dims[1] += 80; p.Loc[1] += 40; p.TextHash = "plan more" })
	r3 := run.round(stAsk{words: "say more in the heading", parts: []string{"section#hero > h1"}}, f3)
	if len(r3.Broken) != 0 {
		t.Errorf("the section broke as the heading inside it grew: %+v", r3.Broken)
	}
	// 4: the section's own background changes, unasked: that breaks it.
	f4 := stEdit(f3, "section#hero", func(p *VMCPart) { p.Bg = "#202040" })
	r4 := run.round(stAsk{words: "the footer is fine"}, f4)
	stBrokenIs(t, "round 4", r4, "section#hero 1")
}

// Settling by hand settles against the newest round the ratchet kept: a round it rejected was a state thrown
// away (a chat puts the subject back to the kept one), and settled.json follows only kept rounds.
func TestSettlingByHandUsesTheRoundTheRatchetKept(t *testing.T) {
	proj := vmcTestProject(t)
	l := vmcTestInit(t, proj)
	frame := VMCPart{Name: "Poster_Frame", Type: "div", Box: [2][3]float64{{0, 0, 0}, {1500, 1000, 0}}, Dims: [3]float64{1500, 1000, 0}, Render: true}
	f0, err := l.Facts(0)
	if err != nil {
		t.Fatal(err)
	}
	f0.Parts = []VMCPart{frame}
	if err := vmcWriteJSON(l.FactsPath(0), f0); err != nil {
		t.Fatal(err)
	}
	vmcRepaint(t, proj, vmcBlue, 300)
	r1, err := l.Snap(t.Context(), VMCSnapOpts{Asked: VMCAsked{Words: "a blue box"}})
	if err != nil {
		t.Fatal(err)
	}
	// Round 1 was rejected, and its frame was narrower.
	r1.Rejected = true
	if err := l.SaveRound(r1); err != nil {
		t.Fatal(err)
	}
	f1, _ := l.Facts(1)
	narrow := frame
	narrow.Box[1][0], narrow.Dims[0] = 1400, 1400
	f1.Parts = []VMCPart{narrow}
	if err := vmcWriteJSON(l.FactsPath(1), f1); err != nil {
		t.Fatal(err)
	}
	if err := l.SettleByHand(t.Context(), "Poster_Frame", "dims.x", 1500, 1, "the frame is right"); err != nil {
		t.Fatal(err)
	}
	if err := l.SettleByHand(t.Context(), "Poster_Frame", "", 0, 0, "as it is"); err != nil {
		t.Fatal(err)
	}
	o, err := OpenVMC(proj, "")
	if err != nil {
		t.Fatal(err)
	}
	stSettledIs(t, "settled by hand after a rejected round", o.Settled, "Poster_Frame.dims.x 0 holds", "Poster_Frame 0 holds")
	for _, se := range o.Settled.Settled {
		if se.Key == "" && se.Settled.Dims[0] != 1500 {
			t.Errorf("the frame was settled as the rejected round had it: %v", se.Settled.Dims)
		}
	}
}

// ---------- rounds settled as Snap settles them, from the comparison on ----------

// stSnapRun settles rounds exactly as vmc.go's Snap does from the comparison on: the person's words read
// into the parts asked about and kept (vmcCmpReadRequest over both rounds' parts), vmcCompare, Asked marked,
// vmcSettleRound with the base round's facts, claims, the ratchet with its rollback, settled.json read back
// between rounds; and the brief's words from a ledger written to disk.
type stSnapRun struct {
	t       *testing.T
	rig     VMCRig
	s       VMCSettledFile
	facts   []VMCFacts
	rounds  []VMCRound
	ratchet bool
}

func stSnapStart(t *testing.T, kind string, f0 VMCFacts) *stSnapRun {
	return &stSnapRun{t: t, rig: VMCRig{Kind: kind}, facts: []VMCFacts{f0}, rounds: []VMCRound{{N: 0, Base: -1}}}
}

func (r *stSnapRun) last() VMCFacts { return r.facts[len(r.facts)-1] }

func (r *stSnapRun) snap(words string, cur VMCFacts) VMCRound {
	r.t.Helper()
	n := len(r.rounds)
	baseN := 0
	for i := n - 1; i >= 0; i-- {
		if !r.rounds[i].Rejected {
			baseN = i
			break
		}
	}
	base := r.facts[baseN]
	asked := VMCAsked{Words: words}
	if words != "" {
		req := vmcCmpReadRoundRequest(words, base, cur)
		asked.Parts, asked.Kept = req.asked, vmcKeptOnly(req.kept, req.asked)
		if len(asked.Parts) > 0 {
			asked.By = "words"
		}
	}
	round := VMCRound{N: n, Base: baseN, Asked: asked}
	changes, regions, err := vmcCompare(base, cur, "", "", r.rig, "")
	if err != nil {
		round.Notes = append(round.Notes, err.Error())
	}
	renamedFrom := map[string]string{}
	for _, c := range changes {
		if c.Kind == "renamed" {
			renamedFrom[c.Part] = strings.TrimPrefix(c.Words, "renamed from ")
		}
	}
	for i := range changes {
		if slices.Contains(asked.Parts, changes[i].Part) || slices.Contains(asked.Parts, renamedFrom[changes[i].Part]) {
			changes[i].Asked = true
		}
	}
	round.Changes, round.Regions = changes, regions
	before := vmcCloneSettled(r.s)
	r.s.Prev = &base
	vmcSettleRound(&r.s, &round, cur)
	r.s.Prev = nil
	if r.ratchet {
		vmcRatchet(slices.Clone(r.rounds), &round)
		if round.Rejected {
			r.s = before
		}
	}
	r.s.Round = n
	b, _ := json.Marshal(r.s)
	var again VMCSettledFile
	if err := json.Unmarshal(b, &again); err != nil {
		r.t.Fatal(err)
	}
	r.s = again
	r.rounds = append(r.rounds, round)
	r.facts = append(r.facts, cur)
	return round
}

// brief writes the run as a ledger and gives the brief's words (no pictures: none were rendered). Each round's
// subject is kept in its state/ as a snap keeps it.
func (r *stSnapRun) brief() string {
	r.t.Helper()
	dir := r.t.TempDir()
	rig := r.rig
	rig.Version, rig.Size, rig.Passes = 1, 64, []string{"clay"}
	rig.Subject, rig.Main = "machine.blend", "three-quarter"
	if rig.Kind == "page" {
		rig.Subject, rig.Main = "index.html", "desktop"
	}
	rig.Views = []VMCView{{Name: rig.Main, Kind: "persp", Width: 64, Height: 64}}
	l := &VMCLedger{Project: dir, Dir: filepath.Join(dir, ".vmc"), Rig: rig, Settled: r.s}
	l.Rig.Dir = l.Dir
	for i, rd := range r.rounds {
		if err := vmcWriteJSON(l.FactsPath(i), r.facts[i]); err != nil {
			r.t.Fatal(err)
		}
		if err := vmcAtomicWrite(filepath.Join(l.StateDir(i), rig.Subject), []byte(fmt.Sprintf("round %d", i))); err != nil {
			r.t.Fatal(err)
		}
		if err := l.SaveRound(rd); err != nil {
			r.t.Fatal(err)
		}
	}
	if err := l.SaveRig(); err != nil {
		r.t.Fatal(err)
	}
	if err := l.SaveSettled(); err != nil {
		r.t.Fatal(err)
	}
	out, err := l.Brief(VMCBudget{Sees: false, Formula: "words"})
	if err != nil {
		r.t.Fatal(err)
	}
	return out.Text
}

// stLandmark is a page's landmark for these tests: a box at x, y, w × h, its parent, plain dark text.
func stLandmark(name, tag, parent string, x, y, w, h float64) VMCPart {
	p := vmcCmpTestLandmark(name, tag, x, y, w, h)
	p.Parent = parent
	p.Color, p.Bg, p.Font = "#111111", "#ffffff", "Inter 16px"
	return p
}

// stHeroPage is a page whose hero is heroH tall, its heading and button pad px below its top.
func stHeroPage(heroH, pad float64) VMCFacts {
	return VMCFacts{Version: 1, Kind: "page", Units: "px", Views: map[string]VMCViewFacts{}, Parts: []VMCPart{
		stLandmark("header", "header", "", 0, 0, 1440, 80),
		stLandmark("section#hero", "section", "", 0, 80, 1440, heroH),
		stLandmark("section#hero > h1", "h1", "section#hero", 220, 80+pad, 1000, 80),
		stLandmark("section#hero > a.cta", "a", "section#hero", 620, 80+pad+120, 200, 56),
		stLandmark("section#features", "section", "", 0, 80+heroH, 1440, 500),
		stLandmark("section#features > h2", "h2", "section#features", 220, 80+heroH+60, 1000, 48),
		stLandmark("footer", "footer", "", 0, 80+heroH+500, 1440, 120),
	}}
}

// A settled section whose own padding goes back to the height the person rejected is broken, though its
// heading and button moved inside it: they moved because its padding did, which doesn't excuse it.
func TestASettledSectionPutBackToTheHeightThePersonRejectedBreaks(t *testing.T) {
	for _, ratchet := range []bool{false, true} {
		run := stSnapStart(t, "page", stHeroPage(900, 300))
		run.ratchet = ratchet
		run.snap("the hero section is too tall", stHeroPage(600, 150))
		run.snap("good. make the features heading bold", stEdit(run.last(), "section#features > h2", func(p *VMCPart) { p.Font = "Inter bold 16px" }))
		stSettledIs(t, "the hero, settled", run.s, "section#hero 1 holds")
		f3 := stEdit(stHeroPage(900, 300), "section#features > h2", func(p *VMCPart) { p.Font = "Inter bold 16px"; p.Color = "#333333" })
		r3 := run.snap("make the features heading a little lighter", f3)
		stBrokenIs(t, "the hero back to 900 px", r3, "section#hero 1 back")
		if r3.Rejected != ratchet {
			t.Errorf("with the ratchet %v the round was rejected %v", ratchet, r3.Rejected)
		}
		if !ratchet {
			if se := run.s.Settled[0]; se.Settled.Dims[1] != 600 && se.Settled.Box[1][1]-se.Settled.Box[0][1] != 600 {
				t.Errorf("the hero's settled box is now %v: it took the height the person rejected", se.Settled.Box)
			}
		}
	}
}

// "Don't touch the boom", "keep the boom as it is", "the boom looks perfect now": the boom isn't asked about, so
// changed it's broken (here, back to what the person rejected), not freed to become its next fix.
func TestWordsThatKeepOrPraiseASettledPartKeepItGuarded(t *testing.T) {
	for _, words := range []string{
		"don't touch the boom this time, just make the arm a bit longer",
		"keep the boom as it is and make the arm a bit longer",
		"the boom looks perfect now. make the arm a bit longer",
		"leave the boom alone, the arm should be a bit longer",
	} {
		run := stSnapStart(t, "blend", stExcavator())
		run.snap("the boom is too long", stBoomShorter(run.last()))
		run.snap("the tracks are too wide", stTracks(run.last()))
		r3 := run.snap(words, stEdit(stEdit(run.last(), "Arm_Body", stSize(0, 2.1)), "Boom_Body", stSize(0, 2.9)))
		if slices.Contains(r3.Asked.Parts, "Boom_Body") || !slices.Contains(r3.Asked.Kept, "Boom_Body") || !slices.Contains(r3.Asked.Parts, "Arm_Body") {
			t.Errorf("%q: asked %v, kept %v", words, r3.Asked.Parts, r3.Asked.Kept)
		}
		stBrokenIs(t, words, r3, "Boom_Body 1 back")
		if len(r3.Unsettled) != 0 {
			t.Errorf("%q unsettled %v", words, r3.Unsettled)
		}
		// The next round doesn't settle the regression: it stays broken.
		r4 := run.snap("the blade is too narrow", stEdit(run.last(), "Blade", stSize(1, 2.4)))
		stBrokenIs(t, words+", next round", r4, "Boom_Body 1 back")
		for _, se := range run.s.Settled {
			if se.Part == "Boom_Body" && (se.Since != 1 || se.Settled.Dims[0] != 2.6) {
				t.Errorf("%q: the boom was settled again as %+v", words, se)
			}
		}
	}
}

// A fix the person praises while asking for something else is accepted, as they saw it; the model putting it
// back to what the person rejected, unasked, then breaks it (instead of the fix being dropped, and the
// regression becoming its fix).
func TestAFixPraisedIsAcceptedAndItsRegressionBreaks(t *testing.T) {
	run := stSnapStart(t, "blend", stExcavator())
	run.snap("the boom is too long", stBoomShorter(run.last()))
	r2 := run.snap("great, the boom is perfect now. make the cab windows shorter", stWindows(run.last()))
	if !slices.Equal(r2.Settled, []string{"Boom_Body"}) || len(r2.Open) != 0 {
		t.Errorf("praised, the boom: settled %v, open %v", r2.Settled, r2.Open)
	}
	stSettledIs(t, "round 2", run.s, "Boom_Body 1 holds")
	r3 := run.snap("the tracks are too wide", stTracks(stEdit(run.last(), "Boom_Body", stSize(0, 2.9))))
	stBrokenIs(t, "the boom put back unasked", r3, "Boom_Body 1 back")
	stWaitingIs(t, "round 3", run.s, "Track_L@3", "Track_R@3")
	run.snap("make the blade wider", stEdit(run.last(), "Blade", stSize(1, 2.4)))
	r5 := run.snap("the counterweight is too deep", stEdit(stEdit(run.last(), "Counterweight", stSize(0, 0.5)), "Boom_Body", stSize(0, 2.6)))
	stBrokenIs(t, "the boom right again", r5)
	if !stHasNote(r5, "Boom_Body holds again") {
		t.Errorf("round 5's notes: %q", r5.Notes)
	}

	// Praised while broken, it stays settled as it was, and the round says how to keep it as it is now.
	run = stSnapStart(t, "blend", stExcavator())
	run.snap("the boom is too long", stBoomShorter(run.last()))
	run.snap("the tracks are too wide", stTracks(run.last()))
	run.snap("make the cab windows shorter", stWindows(stEdit(run.last(), "Boom_Body", stSize(0, 2.9))))
	r4 := run.snap("the boom is fine like that", run.last())
	stBrokenIs(t, "praised while broken", r4, "Boom_Body 1 back")
	if !stHasNote(r4, "speaks of Boom_Body as fine or to be kept, but it no longer matches how it was settled in round 1") {
		t.Errorf("round 4's notes: %q", r4.Notes)
	}
}

// A part named in passing ("make the arm as long as the boom") isn't waiting for a fix: when the model later
// shortens it, unasked, that's said as not asked and never settles; and a request let go when the person moves
// on to other parts isn't "Open" round after round.
func TestAPartNamedInPassingIsntWaitingForAFix(t *testing.T) {
	run := stSnapStart(t, "blend", stExcavator())
	r1 := run.snap("make the arm as long as the boom", stEdit(run.last(), "Arm_Body", stSize(0, 2.9)))
	if !slices.Equal(r1.Asked.Parts, []string{"Arm_Body"}) || !slices.Equal(r1.Asked.Kept, []string{"Boom_Body"}) || len(r1.Open) != 0 {
		t.Errorf("round 1: asked %v, kept %v, open %v", r1.Asked.Parts, r1.Asked.Kept, r1.Open)
	}
	run.snap("the arm looks right. make the blade wider", stEdit(run.last(), "Blade", stSize(1, 2.4)))
	r3 := run.snap("the counterweight is too round", run.last())
	r4 := run.snap("the tracks are too wide", stTracks(stEdit(run.last(), "Boom_Body", stSize(0, 2.0))))
	if len(r4.Open) != 0 {
		t.Errorf("round 4's open: %q (round 3's request was let go: the person moved on)", r4.Open)
	}
	r5 := run.snap("make the cab windows shorter", stWindows(run.last()))
	for _, se := range run.s.Settled {
		if se.Part == "Boom_Body" || se.Part == "Counterweight" {
			t.Errorf("a part changed unasked settled: %+v", se)
		}
	}
	stSettledIs(t, "round 5", run.s, "Arm_Body 1 holds", "Blade 2 holds", "Track_L 4 holds", "Track_R 4 holds")
	_ = r3
	_ = r5
}

// An open request stays open while the person keeps asking about it, or asks for something without naming a
// part ("go on": then its change is the fix); words that keep the part withdraw it; a request about other
// parts lets it go, and a change made then isn't its fix.
func TestAnOpenRequestLastsWhileThePersonKeepsAskingForIt(t *testing.T) {
	cw := stAsk{words: "the counterweight is too round", parts: []string{"Counterweight"}}
	run := stStart(t, stExcavator())
	r1 := run.round(cw, run.last())
	if !slices.Equal(r1.Open, []string{`Counterweight: asked in round 1 ("the counterweight is too round"), not changed yet`}) {
		t.Errorf("round 1's open: %q", r1.Open)
	}
	r2 := run.round(stAsk{words: "the counterweight is still too round", parts: []string{"Counterweight"}}, run.last())
	stWaitingIs(t, "asked again", run.s, "Counterweight?2")
	if len(r2.Open) != 1 {
		t.Errorf("asked again, round 2's open: %q", r2.Open)
	}
	r3 := run.round(stAsk{words: "go on"}, stEdit(run.last(), "Counterweight", stPaint("dark")))
	stWaitingIs(t, "done on 'go on'", run.s, "Counterweight@3")
	if !stHasNote(r3, "Counterweight changed, which round 2 asked for") {
		t.Errorf("round 3's notes: %q", r3.Notes)
	}
	run.round(stAsk{words: "thanks"}, run.last())
	stSettledIs(t, "accepted", run.s, "Counterweight 3 holds")

	// Let go when the person moves on; changed after, it isn't the fix.
	run = stStart(t, stExcavator())
	run.round(cw, run.last())
	r2 = run.round(stAsk{words: "make the blade wider", parts: []string{"Blade"}}, stEdit(run.last(), "Blade", stSize(1, 2.3)))
	if len(r2.Open) != 0 {
		t.Errorf("moved on, round 2's open: %q", r2.Open)
	}
	stWaitingIs(t, "moved on", run.s, "Blade@2")
	r3 = run.round(stAsk{words: "make the cab taller", parts: []string{"Cab"}}, stEdit(stEdit(run.last(), "Cab", stSize(2, 1.5)), "Counterweight", stPaint("dark")))
	stWaitingIs(t, "changed after", run.s, "Cab@3")
	if stHasNote(r3, "Counterweight changed") {
		t.Errorf("a change after the person moved on was taken for the fix: %q", r3.Notes)
	}
	run.round(stAsk{words: "looks good"}, run.last())
	stSettledIs(t, "after", run.s, "Blade 2 holds", "Cab 3 holds")

	// Withdrawn by words that keep it; a round that asked nothing keeps it open.
	run = stStart(t, stExcavator())
	run.round(cw, run.last())
	run.round(stAsk{}, run.last())
	stWaitingIs(t, "a forced round", run.s, "Counterweight?1")
	run.round(stAsk{words: "the counterweight is fine as it is", kept: []string{"Counterweight"}}, run.last())
	stWaitingIs(t, "withdrawn", run.s)
}

// The machine kit's 600 m ground doesn't make a settled boom's 35 cm move noise: the ground is left out of the
// scene's size, and a move is judged against the part's own size too.
func TestABigGroundDoesntHideASettledPartsMove(t *testing.T) {
	ground := stPart("ground", "", [3]float64{0, 0, 0}, [3]float64{600, 600, 0})
	ground.Verts, ground.Faces, ground.Geo = 4, 1, "geo-ground"
	run := stSnapStart(t, "blend", stAdd(stExcavator(), ground))
	run.snap("the boom is too long", stBoomShorter(run.last()))
	run.snap("the tracks are too wide", stTracks(run.last()))
	r3 := run.snap("make the cab windows shorter", stWindows(stEdit(run.last(), "Boom_Body", stShift([3]float64{0.35, 0, 0}))))
	stBrokenIs(t, "the boom moved 35 cm", r3, "Boom_Body 1")
	if r3.Broken[0].Change != "moved 0.35 m along +X" {
		t.Errorf("the break says %q", r3.Broken[0].Change)
	}
	if !slices.ContainsFunc(r3.Changes, func(c VMCChange) bool { return c.Part == "Boom_Body" && c.Kind == "moved" }) {
		t.Errorf("the comparison doesn't say the boom moved: %+v", r3.Changes)
	}
}

// Comparing and settling judge a move with one scene size: a big part taken away (the scene smaller now) with
// the boom nudged 1 cm is the same to both, a change and a break, or neither.
func TestCompareAndSettleJudgeWithOneScale(t *testing.T) {
	crane := stPart("Crane_Mast", "", [3]float64{0, 20, 25}, [3]float64{2, 2, 50})
	run := stSnapStart(t, "blend", stAdd(stExcavator(), crane))
	run.snap("the boom is too long", stBoomShorter(run.last()))
	run.snap("the tracks are too wide", stTracks(run.last()))
	r3 := run.snap("take the crane mast away", stEdit(stRemove(run.last(), "Crane_Mast"), "Boom_Body", stShift([3]float64{0.01, 0, 0})))
	changed := slices.ContainsFunc(r3.Changes, func(c VMCChange) bool { return c.Part == "Boom_Body" })
	broken := slices.ContainsFunc(r3.Broken, func(b VMCBroken) bool { return b.Part == "Boom_Body" })
	if changed != broken {
		t.Errorf("the comparison says the boom changed %v, settling says it broke %v: %+v %+v", changed, broken, r3.Changes, r3.Broken)
	}
}

// A settled bucket carried by the tip of its arm, made longer as asked, holds: the arm grew there, though it
// didn't move. The bucket moving in a way the arm doesn't explain still breaks, and the BROKEN line says the
// request named the part it hangs from.
func TestASettledPartCarriedByItsParentGrowingHolds(t *testing.T) {
	longer := func(f VMCFacts, by float64) VMCFacts {
		return stEdit(f, "Arm_Body", func(p *VMCPart) { p.Box[1][0] += by; p.Dims[0] += by; p.Geo = fmt.Sprintf("geo-Arm_Body-%g", by) })
	}
	run := stSnapStart(t, "blend", stExcavator())
	run.snap("the bucket is too big", stEdit(run.last(), "Bucket", stSize(1, 0.8)))
	run.snap("the tracks are too wide", stTracks(run.last()))
	r3 := run.snap("make the arm longer", stEdit(longer(run.last(), 0.4), "Bucket", stShift([3]float64{0.4, 0, 0})))
	stBrokenIs(t, "carried by the arm's tip", r3)
	i := slices.IndexFunc(r3.Changes, func(c VMCChange) bool { return c.Part == "Bucket" })
	if i < 0 || r3.Changes[i].Followed != "Arm_Body" || r3.Changes[i].Words != "moved 0.40 m along +X as Arm_Body grew" {
		t.Errorf("the bucket's change: %+v", r3.Changes)
	}
	// Moved more than the arm grew: its own move, but on the chain of the arm the request asked about, so a
	// change made with it: settled again as it is now, and said so.
	r4 := run.snap("make the arm a little longer still", stEdit(longer(run.last(), 0.2), "Bucket", stShift([3]float64{0.6, 0, 0})))
	stBrokenIs(t, "moved more than the arm grew", r4)
	i = slices.IndexFunc(r4.Changes, func(c VMCChange) bool { return c.Part == "Bucket" })
	if i < 0 || r4.Changes[i].Followed != "" || r4.Changes[i].With != "Arm_Body" || !stHasNote(r4, "Bucket moved 0.60 m along +X with the asked Arm_Body") {
		t.Errorf("the bucket's change: %+v, notes %q", r4.Changes, r4.Notes)
	}
	// Made as big as the person said it was too big, with the arm asked about again: that breaks it, as a question
	// that says the arm is what it hangs from.
	r5 := run.snap("make the arm a bit longer again", stEdit(longer(run.last(), 0.2), "Bucket", stShift([3]float64{0.2, 0, 0}), stSize(1, 1)))
	stBrokenIs(t, "back to the size the person rejected", r5, "Bucket 1 back")
	b := run.brief()
	if !strings.Contains(b, "Round 5 asked about Arm_Body, which it hangs from, not about Bucket: if the asked change didn't need it, put it back.") {
		t.Errorf("the brief's BROKEN line doesn't say the request named the arm:\n%s", b)
	}

	// The arm asked about but not changed (nothing was done for it), the bucket moved: broken plainly, and the
	// line still says the request was about the arm it hangs from.
	run = stSnapStart(t, "blend", stExcavator())
	run.snap("the bucket is too big", stEdit(run.last(), "Bucket", stSize(1, 0.8)))
	run.snap("the tracks are too wide", stTracks(run.last()))
	r3 = run.snap("make the arm longer", stEdit(run.last(), "Bucket", stShift([3]float64{0, 0.3, 0})))
	stBrokenIs(t, "the arm not changed", r3, "Bucket 1")
	if b := run.brief(); !strings.Contains(b, "BROKEN: Bucket moved 0.30 m along +Y in round 3 (settled at y -0.40 to 0.40 m; now y -0.10 to 0.70 m).") ||
		!strings.Contains(b, "Round 3 asked about Arm_Body, which it hangs from, not about it. Put it back, or ask the person.") {
		t.Errorf("the brief:\n%s", b)
	}
}

// stAboutPage is a page whose about section has an intro paragraph (not a landmark) introH tall above its
// button, the button's background cta.
func stAboutPage(introH float64, cta string) VMCFacts {
	top := 700.0
	button := stLandmark("section#about > a.cta", "a", "section#about", 620, top+60+48+24+introH+24, 200, 56)
	button.Bg = cta
	return VMCFacts{Version: 1, Kind: "page", Units: "px", Views: map[string]VMCViewFacts{}, Parts: []VMCPart{
		stLandmark("header", "header", "", 0, 0, 1440, 80),
		stLandmark("section#hero", "section", "", 0, 80, 1440, 620),
		stLandmark("section#about", "section", "", 0, top, 1440, 60+48+24+introH+24+56+60),
		stLandmark("section#about > h2", "h2", "section#about", 220, top+60, 1000, 48),
		button,
		stLandmark("footer", "footer", "", 0, top+60+48+24+introH+24+56+60, 1440, 120),
	}}
}

// A settled button pushed down inside its section as the words above it (not a landmark) got longer holds:
// it kept its size, its side and its room to the section's bottom, which grew as much.
func TestASettledButtonPushedDownInsideItsSectionHolds(t *testing.T) {
	run := stSnapStart(t, "page", stAboutPage(72, "#2255ff"))
	run.snap("make the about button orange", stAboutPage(72, "#ff8800"))
	r2 := run.snap("nice. the header is fine too", run.last())
	if len(r2.Asked.Parts) != 0 || len(r2.Open) != 0 {
		t.Errorf("praise asked about %v, open %q", r2.Asked.Parts, r2.Open)
	}
	r3 := run.snap("write a longer intro in the about section", stAboutPage(96, "#ff8800"))
	stBrokenIs(t, "pushed down by longer words", r3)
	i := slices.IndexFunc(r3.Changes, func(c VMCChange) bool { return c.Part == "section#about > a.cta" })
	if i < 0 || r3.Changes[i].Words != "moved 24 px down as section#about grew" || r3.Changes[i].Followed != "section#about" {
		t.Errorf("the button's change: %+v", r3.Changes)
	}
	// Moved down inside a section that stayed as it was (a bigger margin above it): its own move, which breaks it.
	f4 := stEdit(stAboutPage(96, "#ff8800"), "section#about > a.cta", stShift([3]float64{0, 10, 0}))
	stBrokenIs(t, "its own move", run.snap("make the footer darker", f4), "section#about > a.cta 1")
}

// A settled heading's own 3 px move inside a section grown 200 px at its bottom is said as 3 px down: the
// section didn't move, so the heading's kept state doesn't slide with the section's middle.
func TestASettledHeadingsSmallMoveInAGrowingSectionIsSaidAsItIs(t *testing.T) {
	page := func(sectionH, headingY float64, color string) VMCFacts {
		f := VMCFacts{Version: 1, Kind: "page", Units: "px", Views: map[string]VMCViewFacts{}, Parts: []VMCPart{
			stLandmark("header", "header", "", 0, 0, 1440, 80),
			stLandmark("section#pricing", "section", "", 0, 80, 1440, sectionH),
			stLandmark("section#pricing > h2", "h2", "section#pricing", 220, headingY, 1000, 48),
			stLandmark("footer", "footer", "", 0, 80+sectionH, 1440, 120),
		}}
		f.Parts[2].Color = color
		return f
	}
	run := stSnapStart(t, "page", page(600, 140, "#111111"))
	run.snap("make the pricing heading blue", page(600, 140, "#2244ff"))
	run.snap("good", page(600, 140, "#2244ff"))
	// The section grown 200 px at its bottom (unasked: it isn't settled), the heading 3 px down in it, in a round
	// asking about the footer. (Asked about the section, the heading's move would be one made with it.)
	f3 := stEdit(page(800, 143, "#2244ff"), "footer", func(p *VMCPart) { p.Font = "Inter 18px" })
	r3 := run.snap("the footer text is too small", f3)
	stBrokenIs(t, "a 3 px move", r3, "section#pricing > h2 1")
	if r3.Broken[0].Change != "moved 3 px down" {
		t.Errorf("the heading's break says %q", r3.Broken[0].Change)
	}
	// The header made 40 px taller pushes the section down whole, the heading with it: its break is still the 3
	// px it moved itself, not more.
	f4 := stEdit(f3, "header", func(p *VMCPart) { p.Box[1][1] += 40; p.Dims[1] += 40; p.Loc[1] += 20 })
	f4 = stEdit(stEdit(f4, "section#pricing", stShift([3]float64{0, 40, 0})), "section#pricing > h2", stShift([3]float64{0, 40, 0}))
	f4 = stEdit(f4, "footer", stShift([3]float64{0, 40, 0}))
	r4 := run.snap("make the header taller", f4)
	stBrokenIs(t, "pushed down with its section", r4, "section#pricing > h2 1")
	if r4.Broken[0].Change != "moved 3 px down" {
		t.Errorf("pushed with its section, the heading's break says %q", r4.Broken[0].Change)
	}
}

// The whole machine moved as asked ("move the whole excavator back a metre"): its settled parts went with it.
// Moved unasked, each breaks, and the brief says them on one line.
func TestAWholeSubjectMovedAsAskedKeepsItsSettlements(t *testing.T) {
	settled := func() *stSnapRun {
		run := stSnapStart(t, "blend", stExcavator())
		run.snap("the boom is too long", stBoomShorter(run.last()))
		run.snap("the tracks are too wide", stTracks(run.last()))
		run.snap("make the cab windows shorter", stWindows(run.last()))
		run.snap("the blade is too narrow", stEdit(run.last(), "Blade", stSize(1, 2.4)))
		return run
	}
	back := func(f VMCFacts) VMCFacts {
		for _, p := range f.Parts {
			f = stEdit(f, p.Name, stShift([3]float64{-1, 0, 0}))
		}
		return f
	}
	run := settled()
	r := run.snap("move the whole excavator back a metre so it sits on the mark", back(run.last()))
	stBrokenIs(t, "moved as asked", r)
	if !stHasNote(r, "Everything moved 1.00 m along -X together, as asked") {
		t.Errorf("the round's notes: %q", r.Notes)
	}
	stSettledIs(t, "moved as asked", run.s, "Boom_Body 1 holds", "Track_L 2 holds", "Track_R 2 holds", "Cab_Window_L 3 holds", "Cab_Window_R 3 holds", "Blade 4 holds")
	// And it holds where it is now.
	stBrokenIs(t, "the round after", run.snap("the counterweight is too deep", stEdit(run.last(), "Counterweight", stSize(0, 0.5))))

	run = settled()
	r = run.snap("make the counterweight a little darker", back(run.last()))
	if len(r.Broken) != 4 {
		t.Fatalf("moved unasked, broken: %+v", r.Broken)
	}
	lines := 0
	for _, l := range strings.Split(run.brief(), "\n") {
		if strings.HasPrefix(l, "BROKEN") {
			lines++
			if !strings.Contains(l, "moved 1.00 m along -X in round 5, together.") {
				t.Errorf("the BROKEN line: %q", l)
			}
		}
	}
	if lines != 1 {
		t.Errorf("%d BROKEN lines for one move of the whole", lines)
	}
}

// The ratchet compares a round with the best only on the views both were scored on against the same target:
// a target pinned for a second view, or a harder photo for the first, doesn't make every round "worse".
func TestTheRatchetComparesOnlyScoresAgainstTheSameTarget(t *testing.T) {
	photo := map[string]string{"three-quarter": "photo-a"}
	rounds := []VMCRound{
		{N: 0, Base: -1, Score: map[string]float64{"three-quarter": 0.62}, ScoredWith: photo},
		{N: 1, Score: map[string]float64{"three-quarter": 0.80}, ScoredWith: photo},
		{N: 2, Score: map[string]float64{"three-quarter": 0.90}, ScoredWith: photo},
	}
	side := VMCRound{N: 3, Score: map[string]float64{"three-quarter": 0.91, "blender-right": 0.55},
		ScoredWith: map[string]string{"three-quarter": "photo-a", "blender-right": "side-b"}}
	if vmcRatchet(rounds, &side); side.Rejected || !side.Best {
		t.Errorf("better on the view both have, a second view scored for the first time: rejected %v best %v %q", side.Rejected, side.Best, side.Notes)
	}
	harder := VMCRound{N: 3, Score: map[string]float64{"three-quarter": 0.70}, ScoredWith: map[string]string{"three-quarter": "photo-a2"}}
	if vmcRatchet(rounds, &harder); harder.Rejected || !harder.Best {
		t.Errorf("against a replaced, harder photo: rejected %v best %v %q", harder.Rejected, harder.Best, harder.Notes)
	}
	worse := VMCRound{N: 3, Score: map[string]float64{"three-quarter": 0.70}, ScoredWith: photo}
	if vmcRatchet(rounds, &worse); !worse.Rejected {
		t.Errorf("worse against the same photo, kept: %q", worse.Notes)
	}
	// The best round after the photo was replaced is the one scored against the new one.
	if got := vmcBestRound(append(slices.Clone(rounds), harder)); got != 3 {
		t.Errorf("the best round is %d", got)
	}
	// Rounds from before the targets were recorded with their scores compare as they did.
	old := []VMCRound{{N: 0, Score: map[string]float64{"v": 0.9}}, {N: 1, Score: map[string]float64{"v": 0.95}}}
	if got := vmcBestRound(old); got != 1 {
		t.Errorf("without targets recorded, the best is %d", got)
	}
}

// A target pinned, or replaced, scores every round again against it, and each score says what it was
// measured against: the rounds then compare on one measure.
func TestAPinnedTargetScoresEveryRoundAgain(t *testing.T) {
	proj := vmcTestProject(t)
	l := vmcTestInit(t, proj)
	ctx := context.Background()
	vmcRepaint(t, proj, vmcBlue, 300)
	if _, err := l.Snap(ctx, VMCSnapOpts{Asked: VMCAsked{Words: "move the box"}}); err != nil {
		t.Fatal(err)
	}
	targetA := filepath.Join(t.TempDir(), "a.png")
	vmcTestPicture(t, targetA, 1500, 1000, vmcBlue, 300, 500)
	if err := l.AddTarget(ctx, "picture", targetA, "", ""); err != nil {
		t.Fatal(err)
	}
	scores := func(when string) (map[int]float64, map[int]string) {
		s, w := map[int]float64{}, map[int]string{}
		for _, n := range l.Rounds() {
			r, err := l.Round(n)
			if err != nil {
				t.Fatal(err)
			}
			v, ok := r.Score["picture"]
			if !ok || r.ScoredWith["picture"] == "" {
				t.Errorf("%s: round %d isn't scored against the target: %v %v", when, n, r.Score, r.ScoredWith)
			}
			s[n], w[n] = v, r.ScoredWith["picture"]
		}
		return s, w
	}
	sa, wa := scores("pinned")
	if sa[1] < 0.99 || sa[0] >= sa[1] {
		t.Errorf("against a picture like round 1: %v", sa)
	}
	targetB := filepath.Join(t.TempDir(), "b.png")
	vmcTestPicture(t, targetB, 1500, 1000, vmcRed, 100, 100)
	if err := l.AddTarget(ctx, "picture", targetB, "", ""); err != nil {
		t.Fatal(err)
	}
	sb, wb := scores("replaced")
	if wb[0] == wa[0] || sb[0] < 0.99 || sb[1] >= sb[0] {
		t.Errorf("against a picture like round 0: %v (was %v), measured against %v (was %v)", sb, sa, wb, wa)
	}
	// A snap now: scored against the same, and the ratchet can compare it.
	vmcTestPicture(t, filepath.Join(proj, "art", "poster.png"), 1500, 1000, vmcRed, 100, 100)
	r, err := l.Snap(ctx, VMCSnapOpts{Asked: VMCAsked{Words: "back as it was"}, Ratchet: true})
	if err != nil {
		t.Fatal(err)
	}
	if r.Rejected || !r.Best || r.ScoredWith["picture"] != wb[0] {
		t.Errorf("round 2: rejected %v best %v, measured against %q", r.Rejected, r.Best, r.ScoredWith["picture"])
	}
}

// A settled bucket goes with its arm and boom as the boom turns (asked): it holds. Turned on its own after, it
// breaks; and sliding along a turning arm, round after round, it breaks by its own slide each time.
func TestASettledGrandchildGoesWithATurningBoomAndBreaksByItsOwnMoves(t *testing.T) {
	raise := func(f VMCFacts, deg float64) VMCFacts {
		q := stQuat(1, deg)
		pivot := stPartOf(f, "Boom_Body").Loc
		for _, name := range []string{"Boom_Body", "Arm_Body", "Bucket"} {
			f = stEdit(f, name, stTurn(q, pivot))
		}
		return f
	}
	run := stSnapStart(t, "blend", stExcavator())
	run.snap("the bucket is too big", stEdit(run.last(), "Bucket", stSize(1, 0.8)))
	run.snap("the tracks are too wide", stTracks(run.last()))
	f3 := raise(run.last(), 20)
	stBrokenIs(t, "went with the boom", run.snap("raise the boom", f3))
	b := stPartOf(f3, "Bucket")
	r4 := run.snap("make the blade wider", stEdit(stEdit(f3, "Blade", stSize(1, 2.4)), "Bucket", stTurn(stQuat(1, 30), b.Loc)))
	stBrokenIs(t, "turned on its own", r4, "Bucket 1")

	// Sliding along a turning arm, round after round, while the request asks about the blade (the boom raised
	// unasked, not settled): it breaks by its own slide each time, whatever the boom did.
	run = stSnapStart(t, "blend", stExcavator())
	run.snap("the bucket is too big", stEdit(run.last(), "Bucket", stSize(1, 0.8)))
	run.snap("the tracks are too wide", stTracks(run.last()))
	slide := func(f VMCFacts) VMCFacts {
		f = raise(f, -10)
		along := stQuat(1, -10).apply([3]float64{1, 0, 0})
		return stEdit(f, "Bucket", stShift([3]float64{0.25 * along[0], 0, 0.25 * along[2]}))
	}
	for i := 0; i < 3; i++ {
		r := run.snap("make the blade wider", stEdit(slide(run.last()), "Blade", stSize(1, 2.4)))
		stBrokenIs(t, fmt.Sprintf("slid along the arm, round %d", r.N), r, "Bucket 1")
		if !strings.HasPrefix(r.Broken[0].Change, "moved ") || r.Broken[0].Near != "" {
			t.Errorf("round %d's break: %+v", r.N, r.Broken[0])
		}
	}

	// The same slides in rounds that ask about the boom it hangs on: made with the asked boom, so each holds as
	// it now is, and the round says so.
	run = stSnapStart(t, "blend", stExcavator())
	run.snap("the bucket is too big", stEdit(run.last(), "Bucket", stSize(1, 0.8)))
	run.snap("the tracks are too wide", stTracks(run.last()))
	for i := 0; i < 3; i++ {
		r := run.snap("raise the boom a little more", slide(run.last()))
		stBrokenIs(t, fmt.Sprintf("slid with the asked boom, round %d", r.N), r)
		if !stHasNote(r, "with the asked Boom_Body, which most likely needed it") {
			t.Errorf("round %d's notes: %q", r.N, r.Notes)
		}
	}
	stSettledIs(t, "after three slides with the boom", run.s, "Bucket 1 holds", "Track_L 2 holds", "Track_R 2 holds")
}

// A fix the words praise is accepted though markup that landed on no part holds the rest waiting.
func TestAKeptFixIsAcceptedThoughTheMarkupLandedNowhere(t *testing.T) {
	run := stStart(t, stExcavator())
	run.round(stAsk{words: "the boom is too long and the windows too tall", parts: []string{"Boom_Body", "Cab_Window_L", "Cab_Window_R"}},
		stWindows(stBoomShorter(run.last())))
	r2 := run.round(stAsk{words: "the boom is perfect now", kept: []string{"Boom_Body"}, markup: true}, run.last())
	stSettledIs(t, "praised, with markup on no part", run.s, "Boom_Body 1 holds")
	stWaitingIs(t, "the windows still wait", run.s, "Cab_Window_L@1", "Cab_Window_R@1")
	if !slices.Equal(r2.Settled, []string{"Boom_Body"}) {
		t.Errorf("round 2 settled %v", r2.Settled)
	}
}

// ---------- changes made for an asked change (the regression study's stick and bucket) ----------

// stDigger is the regression study's excavator as the kit builds it (tests/vmc/ab): parts with no parents,
// each its own object; the stick still the wrong shape the first request asks about.
func stDigger() VMCFacts {
	return VMCFacts{Version: 1, Kind: "blend", Units: "m", Views: map[string]VMCViewFacts{}, Parts: []VMCPart{
		stPart("Tracks", "", [3]float64{0, 0, 0.4}, [3]float64{4.2, 2.4, 0.8}),
		stPart("Upper_House", "", [3]float64{0, 0, 1.2}, [3]float64{3, 2.2, 0.8}),
		stPart("Cab", "", [3]float64{-0.4, 0.6, 2.2}, [3]float64{1, 0.9, 1.2}),
		stPart("Engine_House", "", [3]float64{-1.2, -0.3, 2.0}, [3]float64{0.8, 1.4, 0.8}),
		stPart("Boom", "", [3]float64{3.2, 0, 2.76}, [3]float64{4.28, 0.57, 2.79}),
		stPart("Stick_Ram", "", [3]float64{4.25, 0, 2.43}, [3]float64{2.84, 0.28, 3.28}),
		stPart("Stick", "", [3]float64{5.6, 0, 1.6}, [3]float64{0.95, 0.475, 1.24}),
		stPart("Bucket", "", [3]float64{5.03, 0, 0.8}, [3]float64{1.24, 1.2, 0.81}),
	}}
}

// stStickRight is the stick as the sheet has it (round 1's fix): 0.72 m deep, from z 0.74 to 2.72.
func stStickRight(f VMCFacts) VMCFacts {
	return stEdit(f, "Stick", func(p *VMCPart) {
		p.Dims = [3]float64{0.72, 0.475, 1.98}
		p.Box = stBox([3]float64{5.4, 0, 1.73}, p.Dims)
		p.Loc, p.Geo = [3]float64{5.4, 0, 1.73}, "geo-Stick-sheet"
	})
}

// stBigBucket is the bucket made bigger (1.4 × 1.5 × 1.41 m) on the same pin: its floor 0.2 m in the ground.
func stBigBucket(f VMCFacts) VMCFacts {
	return stEdit(f, "Bucket", func(p *VMCPart) {
		p.Dims = [3]float64{1.4, 1.5, 1.41}
		p.Box = stBox([3]float64{5.03, 0, 0.5}, p.Dims)
		p.Loc, p.Geo = [3]float64{5.03, 0, 0.5}, "geo-Bucket-big"
	})
}

// stRaiseBucket lifts the bucket 0.2 m out of the ground, its pin raised by shortening the stick from below:
// how the study's model fixed the sink. Without the stick, the bucket's pin would hang in the air.
func stRaiseBucket(f VMCFacts) VMCFacts {
	f = stEdit(f, "Bucket", stShift([3]float64{0, 0, 0.2}))
	f = stEdit(f, "Stick", func(p *VMCPart) {
		p.Box[0][2] += 0.2
		p.Dims[2] -= 0.2
		p.Loc[2] += 0.1
		p.Geo = "geo-Stick-raised"
	})
	return stEdit(f, "Stick_Ram", func(p *VMCPart) {
		p.Box[0][2] += 0.2
		p.Dims[2] -= 0.2
		p.Loc[2] += 0.1
		p.Geo = "geo-Stick_Ram-raised"
	})
}

// stTallerEngine is the engine house made taller, as round 5 asks.
func stTallerEngine(f VMCFacts) VMCFacts {
	return stEdit(f, "Engine_House", stSize(2, 1.2))
}

// stDiggerToRound4 runs rounds 1-4 of the study's run: the boom and stick fixed (round 1), the cab (2), the
// bucket made bigger (3), and raised out of the ground by shortening the stick (4, asked about the bucket).
func stDiggerToRound4(t *testing.T, ratchet bool) (*stSnapRun, VMCRound) {
	run := stSnapStart(t, "blend", stDigger())
	run.ratchet = ratchet
	run.snap("the boom and the stick don't pass through the sheet's points", stEdit(stStickRight(run.last()), "Boom", stShift([3]float64{0, 0, 0.1})))
	run.snap("the cab floats 0.1 m above the house: lower it", stEdit(run.last(), "Cab", stShift([3]float64{0, 0, -0.1})))
	run.snap("the bucket looks small: make it bigger, about 1.5 m wide and 1.4 m high", stBigBucket(run.last()))
	r4 := run.snap("the bucket goes 0.2 m below the ground (z = 0). Raise it.", stRaiseBucket(run.last()))
	return run, r4
}

// A settled part changed to make an asked change work (the stick shortened from below so the asked bucket
// stops sinking into the ground) isn't broken: it's said as changed with the asked bucket and settled again as
// it is now, the state it had kept. Told to put such a part back, the study's model undid the asked fix every
// time. A part that touches nothing asked still breaks plainly, and putting the stick back later, unasked,
// breaks it from its new state.
func TestAPartChangedForAnAskedFixIsntBroken(t *testing.T) {
	run, r4 := stDiggerToRound4(t, false)
	stBrokenIs(t, "the stick shortened for the bucket", r4)
	if !stHasNote(r4, "Stick resized: Z size 1.98 to 1.78 m with the asked Bucket, which most likely needed it: it stays settled (since round 1) as it is now.") {
		t.Errorf("round 4's notes: %q", r4.Notes)
	}
	for _, c := range r4.Changes {
		if (c.Part == "Stick" || c.Part == "Stick_Ram") && c.With != "Bucket" {
			t.Errorf("%s's change doesn't say it went with the bucket: %+v", c.Part, c)
		}
	}
	r4.Fresh = true
	if got := vmcRoundWords(&VMCLedger{Rig: VMCRig{Subject: "machine.blend"}}, r4); !strings.Contains(got, "  Stick: Z size 1.98 to 1.78 m (with the asked Bucket)\n") {
		t.Errorf("the snap says:\n%s", got)
	}
	stSettledIs(t, "round 4", run.s, "Boom 1 holds", "Stick 1 holds", "Cab 2 holds")
	stick := run.s.Settled[1]
	if stick.CoupledIn != 4 || stick.With != "Bucket" || stick.Was == nil || stick.Was.Dims[2] != 1.98 || stick.Settled.Dims[2] != 1.78 {
		t.Errorf("the stick's settlement: %+v (was %+v)", stick, stick.Was)
	}
	b := run.brief()
	for _, want := range []string{
		"Stick resized: Z size 1.98 to 1.78 m (with the asked Bucket; settled in round 1)",
		"settled again in round 4, as it changed with the asked Bucket",
	} {
		if !strings.Contains(b, want) {
			t.Errorf("the brief doesn't say %q:\n%s", want, b)
		}
	}
	if strings.Contains(b, "BROKEN") {
		t.Errorf("the brief calls something broken:\n%s", b)
	}

	// Round 5 asks about the engine house; round 6 about the cab, and the model puts the stick back, unasked, the
	// bucket sinking again: the stick breaks from its new state, plainly (nothing asked is near it).
	run.snap("make the engine house taller, up to z = 2.4", stTallerEngine(run.last()))
	stSettledIs(t, "round 5", run.s, "Boom 1 holds", "Stick 1 holds", "Cab 2 holds", "Bucket 4 holds")
	f6 := stEdit(stStickRight(run.last()), "Bucket", stShift([3]float64{0, 0, -0.2}))
	f6 = stEdit(f6, "Cab", stSize(1, 1.1))
	r6 := run.snap("make the cab a bit wider", f6)
	stBrokenIs(t, "the stick put back unasked", r6, "Stick 1", "Bucket 4 back")
	for _, br := range r6.Broken {
		if br.Near != "" {
			t.Errorf("%s broke near %s, though nothing asked is near it", br.Part, br.Near)
		}
	}
	b = run.brief()
	for _, want := range []string{
		"BROKEN: Stick resized: Z size 1.78 to 1.98 m in round 6 (settled at z 0.94 to 2.72 m; now z 0.74 to 2.72 m).",
		"It was settled again in round 4, as it changed with the asked Bucket.",
		"Round 6 wasn't asked to change it. Put it back, or ask the person.",
	} {
		if !strings.Contains(b, want) {
			t.Errorf("the brief doesn't say %q:\n%s", want, b)
		}
	}
}

// A settled part changed with nothing asked anywhere near it breaks plainly, in the same round a part beside
// the asked one changed with it.
func TestAnUnaskedChangeFarFromTheAskedPartStillBreaks(t *testing.T) {
	run := stSnapStart(t, "blend", stDigger())
	run.snap("the boom and the stick don't pass through the sheet's points", stEdit(stStickRight(run.last()), "Boom", stShift([3]float64{0, 0, 0.1})))
	run.snap("the cab floats 0.1 m above the house: lower it", stEdit(run.last(), "Cab", stShift([3]float64{0, 0, -0.1})))
	run.snap("the bucket looks small: make it bigger", stBigBucket(run.last()))
	r4 := run.snap("the bucket goes 0.2 m below the ground: raise it", stEdit(stRaiseBucket(run.last()), "Cab", stShift([3]float64{-0.3, 0, 0})))
	stBrokenIs(t, "the cab raised unasked", r4, "Cab 2")
	if r4.Broken[0].Near != "" {
		t.Errorf("the cab's break is near %q", r4.Broken[0].Near)
	}
	stSettledIs(t, "round 4", run.s, "Boom 1 holds", "Stick 1 holds", "Cab 2 broken")
	if b := run.brief(); !strings.Contains(b, "BROKEN: Cab moved 0.30 m along -X in round 4 (settled at x -0.90 to 0.10 m; now x -1.20 to -0.20 m).") {
		t.Errorf("the brief:\n%s", b)
	}
}

// A part changed with the asked one that went back toward what the person rejected, one the words keep, or one
// settled by hand isn't settled again: it breaks, said as a question when it's near the asked part ("if the
// asked change didn't need it, put it back"), plainly when the words kept it.
func TestAChangeWithTheAskedPartThatUndoesAFixStillBreaksAsAQuestion(t *testing.T) {
	// Back toward the stick the person rejected in round 1.
	run, _ := stDiggerToRound4(t, false)
	run.snap("make the engine house taller", stTallerEngine(run.last()))
	back := stEdit(run.last(), "Bucket", stShift([3]float64{0.3, 0, 0}))
	back = stEdit(back, "Stick", func(p *VMCPart) {
		p.Dims = [3]float64{0.95, 0.475, 1.24}
		p.Box = stBox([3]float64{5.6, 0, 1.6}, p.Dims)
		p.Loc, p.Geo = [3]float64{5.6, 0, 1.6}, "geo-Stick-old"
	})
	r6 := run.snap("move the bucket 0.3 m further out", back)
	stBrokenIs(t, "the stick back as it was rejected", r6, "Stick 1 back")
	if r6.Broken[0].Near != "Bucket" {
		t.Errorf("the stick's break isn't near the bucket: %+v", r6.Broken[0])
	}
	b := run.brief()
	for _, want := range []string{
		"BROKEN? Stick ",
		"Round 6 asked about Bucket, not about Stick: if the asked change didn't need it, put it back. It's going back toward how it was before round 1",
	} {
		if !strings.Contains(b, want) {
			t.Errorf("the brief doesn't say %q:\n%s", want, b)
		}
	}
	if got := vmcBrokenWordsIn(&VMCLedger{}, r6, r6.Broken[0]); !strings.HasPrefix(got, "BROKEN? Stick ") ||
		!strings.Contains(got, "the request asked about Bucket, not about it.") || !strings.HasSuffix(got, "If the asked change didn't need it, put it back.") {
		t.Errorf("the snap says %q", got)
	}

	// Kept in words: "don't touch the stick, raise the bucket".
	run = stSnapStart(t, "blend", stDigger())
	run.snap("the boom and the stick don't pass through the sheet's points", stEdit(stStickRight(run.last()), "Boom", stShift([3]float64{0, 0, 0.1})))
	run.snap("the bucket looks small: make it bigger", stBigBucket(run.last()))
	r3 := run.snap("don't touch the stick; the bucket goes 0.2 m below the ground, raise it", stRaiseBucket(run.last()))
	stBrokenIs(t, "kept in words", r3, "Stick 1")
	if r3.Broken[0].Near != "" || !strings.Contains(run.brief(), "BROKEN: Stick resized") {
		t.Errorf("a part the words keep broke as a question: %+v", r3.Broken[0])
	}
	if slices.ContainsFunc(r3.Changes, func(c VMCChange) bool { return c.Part == "Stick" && c.With != "" }) {
		t.Errorf("a change to a part the words keep is said to go with the asked part: %+v", r3.Changes)
	}

	// Broken already (moved unasked in round 3), then changed again with the asked bucket: the break from before
	// isn't forgiven.
	run = stSnapStart(t, "blend", stDigger())
	run.snap("the boom and the stick don't pass through the sheet's points", stEdit(stStickRight(run.last()), "Boom", stShift([3]float64{0, 0, 0.1})))
	run.snap("the bucket looks small: make it bigger", stBigBucket(run.last()))
	stBrokenIs(t, "moved unasked", run.snap("make the cab a bit wider", stEdit(stEdit(run.last(), "Cab", stSize(1, 1.1)), "Stick", stShift([3]float64{0, 0.2, 0}))), "Stick 1")
	r4 := run.snap("the bucket goes 0.2 m below the ground: raise it", stRaiseBucket(run.last()))
	stBrokenIs(t, "broken before, changed with the asked bucket", r4, "Stick 1")
	if stHasNote(r4, "Stick resized") || run.s.Settled[0].CoupledIn != 0 {
		t.Errorf("a broken settlement was settled again: %q %+v", r4.Notes, run.s.Settled[0])
	}

	// Settled by hand: a question, that says to ask the person if the change needed it.
	run = stSnapStart(t, "blend", stDigger())
	run.snap("the boom and the stick don't pass through the sheet's points", stEdit(stStickRight(run.last()), "Boom", stShift([3]float64{0, 0, 0.1})))
	if err := vmcSettleHand(&run.s, "Stick", 1, run.last(), "", 0, 0, "the stick is right as it is"); err != nil {
		t.Fatal(err)
	}
	run.snap("the bucket looks small: make it bigger", stBigBucket(run.last()))
	r3 = run.snap("the bucket goes 0.2 m below the ground: raise it", stRaiseBucket(run.last()))
	stBrokenIs(t, "settled by hand", r3, "Stick 1")
	if b := run.brief(); !strings.Contains(b, "BROKEN? Stick ") || !strings.Contains(b, "If it did, ask the person: they settled it by hand.") {
		t.Errorf("the brief:\n%s", b)
	}
}

// The ratchet keeps a round whose only changes to settled parts went with the asked part (there's no break),
// and a round whose only breaks are near the asked part when it scores better than the best round; a break
// with nothing asked near it is put back whatever the score.
func TestTheRatchetKeepsARoundThatChangedPartsForTheAskedFix(t *testing.T) {
	run, r4 := stDiggerToRound4(t, true)
	if r4.Rejected || !r4.Best {
		t.Errorf("the stick shortened for the bucket: rejected %v best %v %q", r4.Rejected, r4.Best, r4.Notes)
	}
	stSettledIs(t, "kept", run.s, "Boom 1 holds", "Stick 1 holds", "Cab 2 holds")

	near := VMCBroken{Part: "Stick", Since: 1, Change: "resized", Back: true, Near: "Bucket"}
	far := VMCBroken{Part: "Cab", Since: 2, Change: "moved 0.30 m along +Z"}
	changed := []VMCChange{{Part: "Stick", Kind: "resized"}, {Part: "Cab", Kind: "moved"}, {Part: "Bucket", Kind: "moved", Asked: true}}
	rounds := []VMCRound{{N: 0, Score: map[string]float64{"v": 0.6}}, {N: 1, Score: map[string]float64{"v": 0.7}}}
	for _, c := range []struct {
		what   string
		broken []VMCBroken
		score  float64
		reject bool
	}{
		{"near only, better", []VMCBroken{near}, 0.8, false},
		{"near only, no better", []VMCBroken{near}, 0.7, true},
		{"near and far, better", []VMCBroken{near, far}, 0.9, true},
		{"far only, better", []VMCBroken{far}, 0.9, true},
	} {
		r := VMCRound{N: 2, Changes: changed, Broken: c.broken, Score: map[string]float64{"v": c.score}}
		if vmcRatchet(rounds, &r); r.Rejected != c.reject {
			t.Errorf("%s: rejected %v %q", c.what, r.Rejected, r.Notes)
		}
	}
	// With no scores, a break near the asked part is put back: nothing shows the round better.
	r := VMCRound{N: 2, Changes: changed, Broken: []VMCBroken{near}}
	if vmcRatchet([]VMCRound{{N: 0}, {N: 1}}, &r); !r.Rejected {
		t.Errorf("a near break with no scores was kept")
	}
	// A break that stood from an earlier round (the round didn't change the part) isn't this round's doing.
	r = VMCRound{N: 2, Changes: []VMCChange{{Part: "Bucket", Kind: "moved", Asked: true}}, Broken: []VMCBroken{far}}
	if vmcRatchet([]VMCRound{{N: 0}, {N: 1}}, &r); r.Rejected {
		t.Errorf("a break from before rejected the round: %q", r.Notes)
	}
}

// A fix settles when the next request doesn't name it, as before; said as settled by the person's silence
// unless they praised or kept it in words, said "looks good" to the round, or settled it by hand.
func TestAFixSettledBySilenceIsSaidSo(t *testing.T) {
	run := stSnapStart(t, "blend", stDigger())
	run.snap("the boom and the stick don't pass through the sheet's points", stEdit(stStickRight(run.last()), "Boom", stShift([3]float64{0, 0, 0.1})))
	run.snap("the cab floats 0.1 m above the house: lower it", stEdit(run.last(), "Cab", stShift([3]float64{0, 0, -0.1})))
	run.snap("the cab looks right now. make the bucket bigger", stBigBucket(run.last()))
	run.snap("looks good", run.last())
	silent := map[string]bool{}
	for _, se := range run.s.Settled {
		silent[se.Part] = se.Silent
	}
	if want := map[string]bool{"Boom": true, "Stick": true, "Cab": false, "Bucket": false}; !reflect.DeepEqual(silent, want) {
		t.Errorf("settled by silence: %v, want %v", silent, want)
	}
	b := run.brief()
	lineOf := func(part string) string {
		for _, l := range strings.Split(b, "\n") {
			if strings.HasPrefix(strings.TrimSpace(l), part+" ") && strings.Contains(l, "round ") && strings.Contains(l, "holds") {
				return l
			}
		}
		return ""
	}
	if l := lineOf("Stick"); !strings.HasSuffix(l, "holds; settled by the person's silence after round 1") {
		t.Errorf("the stick's line: %q\n%s", l, b)
	}
	for _, part := range []string{"Cab", "Bucket"} {
		if l := lineOf(part); l == "" || strings.Contains(l, "silence") {
			t.Errorf("%s's line: %q", part, l)
		}
	}
	if !strings.Contains(b, "Settled by the person's silence: they stopped asking about it, but never said it's right.") {
		t.Errorf("the brief doesn't say what silence means:\n%s", b)
	}
	// Praised though it changed again that round: settled as the person saw it, approved, and broken.
	run2 := stSnapStart(t, "blend", stDigger())
	run2.snap("the cab floats 0.1 m above the house: lower it", stEdit(run2.last(), "Cab", stShift([3]float64{0, 0, -0.1})))
	r2 := run2.snap("the cab looks right now. make the bucket bigger", stEdit(stBigBucket(run2.last()), "Cab", stShift([3]float64{0, 0.3, 0})))
	stBrokenIs(t, "praised and moved", r2, "Cab 1")
	if len(run2.s.Settled) != 1 || run2.s.Settled[0].Silent {
		t.Errorf("praised and moved: %+v", run2.s.Settled)
	}
	// Settled by hand, as it is: approved.
	if err := vmcSettleHand(&run.s, "Stick", 4, run.last(), "", 0, 0, ""); err != nil {
		t.Fatal(err)
	}
	for _, se := range run.s.Settled {
		if se.Part == "Stick" && (se.Silent || se.By != "hand") {
			t.Errorf("settled by hand: %+v", se)
		}
	}
	b = run.brief()
	if l := lineOf("Stick"); l == "" || strings.Contains(l, "silence") {
		t.Errorf("settled by hand, the stick's line: %q", l)
	}
	// ledger.md, the person's own history, says it to them.
	se := VMCSettled{Part: "Stick", Since: 1, Request: "the stick is too short", By: "accepted", State: "holds", Silent: true, CoupledIn: 4, With: "Bucket"}
	if got, want := vmcSettledSentence(se, "m"), `Stick: settled by your silence after round 1 ("the stick is too short"), settled again in round 4 as it changed with the asked Bucket, holds.`; got != want {
		t.Errorf("ledger.md's line:\n got %s\nwant %s", got, want)
	}
	se.Silent = false
	if got := vmcSettledSentence(se, "m"); !strings.HasPrefix(got, `Stick: settled in round 1 ("the stick is too short")`) {
		t.Errorf("ledger.md's line for one approved: %s", got)
	}
}

// A part changed with one that changed with the asked part (the boom raised with the stick, to lift the asked
// bucket) went with it too, two steps from it. Nothing couples when the asked part didn't change itself, or
// through a backdrop (a ground touches every part on it), and a change of paint is never one an asked change
// needed.
func TestOnlyAChangeMadeForAnAskedChangeIsCoupled(t *testing.T) {
	// The boom, stick and ram raised 0.2 m with the bucket: the boom doesn't touch the bucket, but the stick does.
	run := stSnapStart(t, "blend", stDigger())
	run.snap("the boom and the stick don't pass through the sheet's points", stEdit(stStickRight(run.last()), "Boom", stShift([3]float64{0, 0, 0.1})))
	run.snap("the bucket looks small: make it bigger", stBigBucket(run.last()))
	f := run.last()
	for _, p := range []string{"Boom", "Stick", "Stick_Ram", "Bucket"} {
		f = stEdit(f, p, stShift([3]float64{0, 0, 0.2}))
	}
	r3 := run.snap("the bucket goes 0.2 m below the ground: raise it", f)
	stBrokenIs(t, "the boom raised with the stick", r3)
	for _, n := range []string{"Boom moved 0.20 m along +Z with the asked Bucket", "Stick moved 0.20 m along +Z with the asked Bucket"} {
		if !stHasNote(r3, n) {
			t.Errorf("round 3's notes don't say %q: %q", n, r3.Notes)
		}
	}

	// The bucket asked about but not changed: the stick changed beside it wasn't changed for it.
	run = stSnapStart(t, "blend", stDigger())
	run.snap("the boom and the stick don't pass through the sheet's points", stEdit(stStickRight(run.last()), "Boom", stShift([3]float64{0, 0, 0.1})))
	run.snap("the bucket looks small: make it bigger", stBigBucket(run.last()))
	r3 = run.snap("the bucket goes 0.2 m below the ground: raise it", stEdit(run.last(), "Stick", stShift([3]float64{0, 0.2, 0})))
	stBrokenIs(t, "the asked bucket unchanged", r3, "Stick 1")
	if r3.Broken[0].Near != "" {
		t.Errorf("a break beside an asked part that didn't change is a question: %+v", r3.Broken[0])
	}

	// Repainted with the asked bucket: its paint wasn't needed.
	run = stSnapStart(t, "blend", stDigger())
	run.snap("the boom and the stick don't pass through the sheet's points", stEdit(stStickRight(run.last()), "Boom", stShift([3]float64{0, 0, 0.1})))
	run.snap("the bucket looks small: make it bigger", stBigBucket(run.last()))
	r3 = run.snap("the bucket goes 0.2 m below the ground: raise it", stEdit(stEdit(run.last(), "Bucket", stShift([3]float64{0, 0, 0.2})), "Stick", stPaint("black")))
	stBrokenIs(t, "the stick repainted", r3, "Stick 1")
	if stHasNote(r3, "Stick repainted") || slices.ContainsFunc(r3.Changes, func(c VMCChange) bool { return c.Part == "Stick" && c.With != "" }) {
		t.Errorf("a repaint was taken for a change made with the asked bucket: %q %+v", r3.Notes, r3.Changes)
	}
	// Raised for the bucket and repainted too: its new place and shape are kept, and the paint breaks it.
	run = stSnapStart(t, "blend", stDigger())
	run.snap("the boom and the stick don't pass through the sheet's points", stEdit(stStickRight(run.last()), "Boom", stShift([3]float64{0, 0, 0.1})))
	run.snap("the bucket looks small: make it bigger", stBigBucket(run.last()))
	r3 = run.snap("the bucket goes 0.2 m below the ground: raise it", stEdit(stRaiseBucket(run.last()), "Stick", stPaint("black")))
	stBrokenIs(t, "raised and repainted", r3, "Stick 1")
	if !stHasNote(r3, "Stick resized: Z size 1.98 to 1.78 m with the asked Bucket, which most likely needed it: it stays settled (since round 1) in its new place and shape.") ||
		!strings.HasPrefix(r3.Broken[0].Change, "repainted") {
		t.Errorf("raised and repainted: notes %q, break %+v", r3.Notes, r3.Broken)
	}

	// The ground (a backdrop) made bigger as asked: the tracks standing on it moved on their own.
	ground := stPart("Ground", "", [3]float64{0, 0, 0}, [3]float64{600, 600, 0})
	run = stSnapStart(t, "blend", stAdd(stDigger(), ground))
	run.snap("the tracks are too short", stEdit(run.last(), "Tracks", stSize(0, 4.6)))
	run.snap("the cab floats 0.1 m above the house: lower it", stEdit(run.last(), "Cab", stShift([3]float64{0, 0, -0.1})))
	f4 := stEdit(stEdit(run.last(), "Ground", stSize(0, 800)), "Tracks", stShift([3]float64{0.5, 0, 0}))
	r4 := run.snap("make the ground bigger", f4)
	stBrokenIs(t, "the tracks moved on the asked ground", r4, "Tracks 1")
}
