package main

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

// ---------- a part made to match the asked one (the rerun's handrails, tests/vmc/ab/REPORT-2.md) ----------

// twMachine is the rerun's excavator as its run 2 had it, cut down: tracks, a frame on them, an engine deck, a
// counterweight, a cab and a boom, and two thin handrails along the sides at y 1.3 and -1.3 m, apart from
// everything (as check.py's "floats" said of them): the front one and the rear one, the same 1.2 m beam.
func twMachine() VMCFacts {
	return VMCFacts{Version: 1, Kind: "blend", Units: "m", Views: map[string]VMCViewFacts{}, Parts: []VMCPart{
		stPart("Tracks", "", [3]float64{0, 0, 0.45}, [3]float64{4.2, 2.8, 0.9}),
		stPart("Frame", "", [3]float64{0, 0, 0.95}, [3]float64{3.2, 2.2, 0.3}),
		stPart("Engine_Deck", "", [3]float64{-0.85, 0, 1.5}, [3]float64{1.3, 2, 0.8}),
		stPart("Counterweight", "", [3]float64{-1.4, 0, 1.6}, [3]float64{0.4, 2.4, 0.95}),
		stPart("Cab", "", [3]float64{0.65, 0.6, 2.0}, [3]float64{1.3, 1.0, 1.8}),
		stPart("Boom", "", [3]float64{2.5, 0, 2.5}, [3]float64{3.0, 0.5, 1.5}),
		stPart("Handrail_Front", "", [3]float64{0.8, 1.3, 1.15}, [3]float64{1.2, 0.05, 0.05}),
		stPart("Handrail_Rear", "", [3]float64{0.8, -1.3, 1.15}, [3]float64{1.2, 0.05, 0.05}),
	}}
}

// snapAsked is snap with the parts asked about given as well as read from the words, as `chimera vmc snap
// --asked … --asked-parts …` gives them (the rerun's person names a part by its line: "k.beam on line 39").
func (r *stSnapRun) snapAsked(words string, parts []string, cur VMCFacts) VMCRound {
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
	asked := VMCAsked{Words: words, Parts: slices.Clone(parts), By: "hand"}
	if words != "" {
		req := vmcCmpReadRequest(words, vmcAllParts(base.Parts, cur.Parts))
		for _, p := range req.asked {
			asked.Parts = vmcAddName(asked.Parts, p)
		}
		asked.Kept = vmcKeptOnly(req.kept, asked.Parts)
	}
	round := VMCRound{N: n, Base: baseN, Asked: asked}
	changes, regions, err := vmcCompare(base, cur, "", "", r.rig, "")
	if err != nil {
		round.Notes = append(round.Notes, err.Error())
	}
	for i := range changes {
		if slices.Contains(asked.Parts, changes[i].Part) {
			changes[i].Asked = true
		}
	}
	round.Changes, round.Regions = changes, regions
	r.s.Prev = &base
	vmcSettleRound(&r.s, &round, cur)
	r.s.Prev = nil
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

// twLower moves the named parts dz along Z.
func twLower(f VMCFacts, dz float64, parts ...string) VMCFacts {
	for _, p := range parts {
		f = stEdit(f, p, stShift([3]float64{0, 0, dz}))
	}
	return f
}

// twRearSettled runs the rerun's rounds 5 and 6: the rear handrail asked about and lowered (the front one
// lowered with it, unasked), then the engine deck asked about, so the rear rail settles.
func twRearSettled(t *testing.T) *stSnapRun {
	t.Helper()
	run := stSnapStart(t, "blend", twMachine())
	run.snapAsked("It renders, but the shape has these problems:\n- k.beam on line 37 floats. Make them touch or overlap.",
		[]string{"Handrail_Rear"}, twLower(run.last(), -0.1, "Handrail_Rear", "Handrail_Front"))
	run.snapAsked("Make the engine house taller, up to z = 2.4.", []string{"Engine_Deck"}, stEdit(run.last(), "Engine_Deck", stSize(2, 1.2)))
	stSettledIs(t, "the rear rail settled", run.s, "Handrail_Rear 1 holds")
	return run
}

// The rear handrail lowered by the same 5 cm as the asked front one, to match it, though the two don't touch:
// it's changed with the asked Handrail_Front, not broken, and settled again as it is now. Told to put it back,
// the rerun's model did, undid the asked fix with it, and both rails floated (round 7 of its run 2).
func TestATwinChangedTheSameAsTheAskedPartIsntBroken(t *testing.T) {
	run := twRearSettled(t)
	r3 := run.snapAsked("It renders, but the shape has these problems:\n- k.beam on line 39 floats. Make them touch or overlap.",
		[]string{"Handrail_Front"}, twLower(run.last(), -0.05, "Handrail_Front", "Handrail_Rear"))
	stBrokenIs(t, "the rear rail lowered to match", r3)
	for _, c := range r3.Changes {
		if c.Part == "Handrail_Rear" && c.With != "Handrail_Front" {
			t.Errorf("the rear rail's change doesn't say it went with the front one: %+v", c)
		}
	}
	if want := "Handrail_Rear moved 0.05 m along -Z, the same as the asked Handrail_Front: it stays settled (since round 1) as it is now."; !stHasNote(r3, want) {
		t.Errorf("round 3's notes don't say %q: %q", want, r3.Notes)
	}
	rear := run.s.Settled[slices.IndexFunc(run.s.Settled, func(se VMCSettled) bool { return se.Part == "Handrail_Rear" })]
	if rear.State != "holds" || rear.CoupledIn != 3 || rear.With != "Handrail_Front" || rear.Was == nil || rear.Settled.Box[0][2] > 0.976 {
		t.Errorf("the rear rail's settlement: %+v", rear)
	}
	b := run.brief()
	for _, want := range []string{
		"  Handrail_Rear moved 0.05 m along -Z (with the asked Handrail_Front; settled in round 1)",
		"settled again in round 3, as it changed with the asked Handrail_Front",
	} {
		if !strings.Contains(b, want) {
			t.Errorf("the brief doesn't say %q:\n%s", want, b)
		}
	}
	if strings.Contains(b, "BROKEN") {
		t.Errorf("the brief calls something broken:\n%s", b)
	}
	// Put back the next round, unasked, while the counterweight is asked about: that breaks it, from where it
	// was settled again.
	r4 := run.snapAsked("Make the counterweight bigger.", []string{"Counterweight"},
		stEdit(twLower(run.last(), 0.05, "Handrail_Rear"), "Counterweight", stSize(2, 1.25)))
	stBrokenIs(t, "the rear rail put back unasked", r4, "Handrail_Rear 1")
}

// What the twin rule takes as a pair or a row: a name less its side, end, level and numbers.
func TestATwinsNameIsTheAskedPartsButForItsSide(t *testing.T) {
	for name, stem := range map[string]string{
		"Handrail_Front": "handrail", "Handrail_Rear": "handrail", "Track_L": "track", "TrackRight": "track",
		"Cab_Window_R": "cab_window", "Ladder_Step2": "ladder_step", "Ladder_Step.001": "ladder_step",
		"Handrail_Post_Front_L": "handrail_post", "Left_Lift_Ram": "lift_ram", "Mudguard_Rear_Right": "mudguard",
		"Engine_Handrail_Left": "engine_handrail", "Boom_Ram": "boom_ram", "Boom": "boom", "Left": "", "001": "",
	} {
		if got := vmcStTwinStem(name); got != stem {
			t.Errorf("%s: stem %q, want %q", name, got, stem)
		}
	}
}

// Parts changed the same as the asked one that aren't its twin made to match it still break: the whole subject
// moved together, most of it moved as one, a part of another name that happens to move as far, the twin moved
// another amount, or made another change besides.
func TestASameChangeThatIsntATwinMadeToMatchStillBreaks(t *testing.T) {
	ask := func(run *stSnapRun, cur VMCFacts) VMCRound {
		t.Helper()
		return run.snapAsked("It renders, but the shape has these problems:\n- k.beam on line 39 floats.", []string{"Handrail_Front"}, cur)
	}
	all := []string{"Tracks", "Frame", "Engine_Deck", "Counterweight", "Cab", "Boom", "Handrail_Front", "Handrail_Rear"}
	rearBroke := func(what string, r VMCRound) {
		t.Helper()
		i := slices.IndexFunc(r.Broken, func(b VMCBroken) bool { return b.Part == "Handrail_Rear" })
		if i < 0 {
			t.Errorf("%s: the rear rail isn't broken: %+v", what, r.Broken)
			return
		}
		if r.Broken[i].Near != "" || slices.ContainsFunc(r.Changes, func(c VMCChange) bool { return c.Part == "Handrail_Rear" && c.With != "" }) {
			t.Errorf("%s: the rear rail's break is said as changed with the asked part: %+v", what, r.Broken[i])
		}
	}

	// The whole machine moved a metre along X (the rails made longer the same way too): no one part's move.
	run := twRearSettled(t)
	f := run.last()
	for _, p := range all {
		f = stEdit(f, p, stShift([3]float64{1, 0, 0}))
	}
	for _, p := range []string{"Handrail_Front", "Handrail_Rear"} {
		f = stEdit(f, p, stSize(0, 1.4))
	}
	rearBroke("the whole machine moved", ask(run, f))

	// Most of it lowered 5 cm as one (all but the tracks and the frame): a group, not a pair.
	run = twRearSettled(t)
	rearBroke("most of it lowered as one", ask(run, twLower(run.last(), -0.05, "Engine_Deck", "Counterweight", "Cab", "Boom", "Handrail_Front", "Handrail_Rear")))

	// The counterweight, settled, lowered by the same 5 cm as the asked front rail, far from it: no twin of it.
	run = stSnapStart(t, "blend", twMachine())
	run.snapAsked("the counterweight is too short, and the rear rail floats", []string{"Counterweight", "Handrail_Rear"},
		stEdit(twLower(run.last(), -0.1, "Handrail_Rear"), "Counterweight", stSize(2, 1.1)))
	run.snapAsked("Make the engine house taller.", []string{"Engine_Deck"}, stEdit(run.last(), "Engine_Deck", stSize(2, 1.2)))
	r3 := ask(run, twLower(run.last(), -0.05, "Handrail_Front", "Counterweight"))
	stBrokenIs(t, "the counterweight lowered as far", r3, "Counterweight 1")
	if r3.Broken[0].Near != "" {
		t.Errorf("the counterweight's break is a question: %+v", r3.Broken[0])
	}

	// The rear rail lowered twice as far as the asked front one.
	run = twRearSettled(t)
	rearBroke("lowered another amount", ask(run, twLower(twLower(run.last(), -0.05, "Handrail_Front"), -0.1, "Handrail_Rear")))

	// The rear rail lowered as far, and made longer too.
	run = twRearSettled(t)
	rearBroke("lowered as far and made longer", ask(run, stEdit(twLower(run.last(), -0.05, "Handrail_Front", "Handrail_Rear"), "Handrail_Rear", stSize(0, 1.5))))
}
