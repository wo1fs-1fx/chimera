package main

import (
	"strings"
	"testing"
)

// wbLine is the brief's line that starts with prefix, with the lines indented under it.
func wbLine(b, prefix string) string {
	lines := strings.Split(b, "\n")
	for i, l := range lines {
		if !strings.HasPrefix(l, prefix) {
			continue
		}
		out := l
		for _, m := range lines[i+1:] {
			if !strings.HasPrefix(m, "  ") {
				break
			}
			out += "\n" + m
		}
		return out
	}
	return ""
}

// A BROKEN line says where the part was settled and where it is now, by what changed: told only that the front
// handrail "moved 0.45 m along -Z", the rerun's model put it back where it was before it was fixed, four rounds
// running (W's run 2, tests/vmc/ab/REPORT-2.md). Going back toward that, it says where that was too; and the
// lines after, while it isn't back, say it again.
func TestABrokenLineSaysWhereThePartWasSettledAndWhereItIsNow(t *testing.T) {
	run := stSnapStart(t, "blend", twMachine())
	run.snapAsked("It renders, but the shape has these problems:\n- k.beam on line 37 (x 0.2 to 1.4, height 1.1 to 1.2) floats.",
		[]string{"Handrail_Front"}, twLower(run.last(), 0.5, "Handrail_Front", "Handrail_Rear"))
	run.snapAsked("Make the engine house taller.", []string{"Engine_Deck"}, stEdit(run.last(), "Engine_Deck", stSize(2, 1.2)))
	stSettledIs(t, "the front rail settled", run.s, "Handrail_Front 1 holds")
	// Round 3: the rear rail asked about, the front lowered with it to match: settled again, lower.
	run.snapAsked("It renders, but the shape has these problems:\n- k.beam on line 40 (x 0.2 to 1.4, height 1.6 to 1.7) floats.",
		[]string{"Handrail_Rear"}, twLower(run.last(), -0.05, "Handrail_Front", "Handrail_Rear"))
	// Round 4: both lowered 0.45 m, the front back where it was before round 1's fix.
	r4 := run.snapAsked("It renders, but the shape has these problems:\n- k.beam on line 40 (x 0.2 to 1.4, height 1.6 to 1.6) floats.",
		[]string{"Handrail_Rear"}, twLower(run.last(), -0.45, "Handrail_Front", "Handrail_Rear"))
	stBrokenIs(t, "the front rail back where it was", r4, "Handrail_Front 1 back")
	want := `BROKEN? Handrail_Front moved 0.45 m along -Z in round 4 (settled at z 1.575 to 1.625 m; now z 1.125 to 1.175 m). ` +
		`It was settled in round 1 ("It renders, but the shape has these problems: - k.beam on line 37 (x 0.2 to 1.4, height 1.1 to 1.2) floats."). ` +
		`It was settled again in round 3, as it changed with the asked Handrail_Rear.` + "\n" +
		`  Round 4 asked about Handrail_Rear, not about Handrail_Front: if the asked change didn't need it, put it back. ` +
		`It's going back toward how it was before round 1 (z 1.125 to 1.175 m), which the person asked to change.`
	if got := wbLine(run.brief(), "BROKEN"); got != want {
		t.Errorf("round 4's line:\n%s\nwant\n%s", got, want)
	}
	// Round 5 asks about the counterweight and leaves the rail as it is: still broken, still saying where.
	run.snapAsked("Make the counterweight bigger.", []string{"Counterweight"}, stEdit(run.last(), "Counterweight", stSize(2, 1.25)))
	want = `BROKEN: Handrail_Front moved 0.45 m along -Z, and it isn't back yet (settled at z 1.575 to 1.625 m; now z 1.125 to 1.175 m). ` +
		`It was settled in round 1`
	if got := wbLine(run.brief(), "BROKEN"); !strings.HasPrefix(got, want) || !strings.Contains(got, "before round 1 (z 1.125 to 1.175 m)") {
		t.Errorf("round 5's line:\n%s\nwant it to start\n%s", got, want)
	}
}

// Where, as each kind of break says it: only the measures that changed, to the centimetre when every side is on
// one; a part gone, by its whole box; turned, by its angles; a page's landmark, in pixels; parts broken together,
// each; past the five lines, beside the first few names. A repaint has no place to say.
func TestWhereABreakSaysItIsByWhatChanged(t *testing.T) {
	settle := func(f VMCFacts, part string) *stSnapRun {
		t.Helper()
		run := stSnapStart(t, "blend", f)
		if err := vmcSettleHand(&run.s, part, 0, f, "", 0, 0, "as it is"); err != nil {
			t.Fatal(err)
		}
		return run
	}
	for _, c := range []struct {
		what string
		edit func(VMCFacts) VMCFacts
		want string
	}{
		{"moved along X and Z", func(f VMCFacts) VMCFacts { return stEdit(f, "Cab", stShift([3]float64{0.3, 0, -0.1})) },
			"BROKEN: Cab moved 0.30 m along +X and 0.10 m along -Z in round 1 (settled at x 0.00 to 1.30 m, z 1.10 to 2.90 m; now x 0.30 to 1.60 m, z 1.00 to 2.80 m)."},
		{"made shorter from below", func(f VMCFacts) VMCFacts {
			return stEdit(f, "Boom", func(p *VMCPart) { p.Box[0][2] += 0.25; p.Dims[2] -= 0.25; p.Geo = "geo-Boom-short" })
		}, "BROKEN: Boom resized: Z size 1.50 to 1.25 m in round 1 (settled at z 1.75 to 3.25 m; now z 2.00 to 3.25 m)."},
		{"gone", func(f VMCFacts) VMCFacts { return stRemove(f, "Cab") },
			"BROKEN: Cab removed in round 1 (settled at x 0.00 to 1.30 m, y 0.10 to 1.10 m, z 1.10 to 2.90 m)."},
		{"turned", func(f VMCFacts) VMCFacts { return stEdit(f, "Cab", stFacing(stQuat(2, 90))) },
			"BROKEN: Cab turned 90° about Z in round 1 (settled at Z angle 0°; now Z angle 90°)."},
		{"repainted", func(f VMCFacts) VMCFacts { return stEdit(f, "Cab", stPaint("black")) },
			"BROKEN: Cab repainted (its materials' settings changed) in round 1. It was settled by hand"},
	} {
		part := "Cab"
		if strings.Contains(c.want, "Boom") {
			part = "Boom"
		}
		run := settle(twMachine(), part)
		run.snapAsked("make the counterweight bigger", []string{"Counterweight"}, c.edit(stEdit(run.last(), "Counterweight", stSize(2, 1.25))))
		if got := wbLine(run.brief(), "BROKEN"); !strings.HasPrefix(got, c.want) {
			t.Errorf("%s:\n%s\nwant it to start\n%s", c.what, got, c.want)
		}
	}

	// A page's heading, in pixels.
	run := stSnapStart(t, "page", stHeroPage(600, 150))
	if err := vmcSettleHand(&run.s, "section#hero > h1", 0, run.last(), "", 0, 0, "the heading is right"); err != nil {
		t.Fatal(err)
	}
	run.snap("make the features heading bigger", stEdit(stHeroPage(600, 110), "section#features > h2", stSize(1, 60)))
	if got, want := wbLine(run.brief(), "BROKEN"), "BROKEN: section#hero > h1 moved 40 px up in round 1 (settled at y 230 to 310 px; now y 190 to 270 px)."; !strings.HasPrefix(got, want) {
		t.Errorf("a page:\n%s\nwant it to start\n%s", got, want)
	}

	// Both rails, settled by hand, raised 5 cm together: each said in the one line.
	run = stSnapStart(t, "blend", twMachine())
	for _, p := range []string{"Handrail_Front", "Handrail_Rear"} {
		if err := vmcSettleHand(&run.s, p, 0, run.last(), "", 0, 0, "as it is"); err != nil {
			t.Fatal(err)
		}
	}
	run.snapAsked("make the counterweight bigger", []string{"Counterweight"},
		twLower(stEdit(run.last(), "Counterweight", stSize(2, 1.25)), 0.05, "Handrail_Front", "Handrail_Rear"))
	want := "BROKEN: Handrail_Front and Handrail_Rear moved 0.05 m along +Z in round 1, together. They were settled in round 0. " +
		"Handrail_Front was settled at z 1.125 to 1.175 m and is now at z 1.175 to 1.225 m; Handrail_Rear was settled at z 1.125 to 1.175 m and is now at z 1.175 to 1.225 m.\n" +
		"  Round 1 wasn't asked to change them. Put them back, or ask the person."
	if got := wbLine(run.brief(), "BROKEN"); got != want {
		t.Errorf("two together:\n%s\nwant\n%s", got, want)
	}
}
