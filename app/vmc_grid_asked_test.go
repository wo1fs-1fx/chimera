package main

import (
	"math"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// ---------- back and forth through a change made with the asked part ----------

// gaPart is a part of a grid test's scene: a box in metres, in 1 m cubes from the origin.
func gaPart(name string, lo, hi [3]float64) VMCPart {
	mid, dims := [3]float64{}, [3]float64{}
	for i := 0; i < 3; i++ {
		mid[i], dims[i] = (lo[i]+hi[i])/2, hi[i]-lo[i]
	}
	return stPart(name, "", mid, dims)
}

// gaFacts are a round's facts of parts, with the cube grid frame g (1 m cubes from the origin) measuring them:
// each cube their boxes cover full of the part.
func gaFacts(g VMCGridFrame, parts ...VMCPart) VMCFacts {
	cells := map[[3]int]vmcCell{}
	for _, p := range parts {
		var lo, hi [3]int
		for i := 0; i < 3; i++ {
			lo[i], hi[i] = int(math.Floor(p.Box[0][i]+1e-9)), int(math.Ceil(p.Box[1][i]-1e-9))-1
		}
		cells = vmcTestBox(cells, p.Name, lo, hi)
	}
	return VMCFacts{Version: 1, Kind: "blend", Units: "m", Views: map[string]VMCViewFacts{}, Parts: parts, Grid: vmcTestGrid(g, cells)}
}

// gaBackForth writes rounds 0 to n-1 of a visual memory with the cube grid (each round asked words and the parts
// given, compared with the one before), then measures round n's back and forth as Snap does (vmcCubesForRound),
// asked about parts.
func gaBackForth(t *testing.T, facts []VMCFacts, words []string, asked [][]string) VMCRound {
	t.Helper()
	g := vmcTestFrame()
	dir := t.TempDir()
	l := &VMCLedger{Project: dir, Dir: filepath.Join(dir, ".vmc"), Rig: VMCRig{Version: 1, Kind: "blend", Subject: "machine.blend", Grid: &g}}
	n := len(facts) - 1
	for i := 0; i < n; i++ {
		if err := vmcWriteJSON(l.FactsPath(i), facts[i]); err != nil {
			t.Fatal(err)
		}
		if err := l.SaveRound(VMCRound{N: i, Base: i - 1, Asked: VMCAsked{Words: words[i], Parts: asked[i]}}); err != nil {
			t.Fatal(err)
		}
	}
	round := VMCRound{N: n, Base: n - 1, Asked: VMCAsked{Words: words[n], Parts: asked[n], By: "hand"}}
	changes, _, err := vmcCompare(facts[n-1], facts[n], "", "", l.Rig, "")
	if err != nil {
		t.Fatal(err)
	}
	for i := range changes {
		changes[i].Asked = slices.Contains(asked[n], changes[i].Part)
	}
	round.Changes = changes
	l.vmcCubesForRound(&round, facts[n-1], facts[n])
	return round
}

// gaBackOf is the round's back and forth around part.
func gaBackOf(t *testing.T, r VMCRound, part string) VMCBackForth {
	t.Helper()
	for _, bf := range r.BackAndForth {
		if slices.Contains(bf.Parts, part) {
			return bf
		}
	}
	t.Fatalf("no back and forth around %s: %+v", part, r.BackAndForth)
	return VMCBackForth{}
}

// A place that went back and forth through a change the settle rule counts as made with the asked part went back
// as asked, as the settle rule doesn't call it a break: the ram put back up under the boom the request asked
// about (it touches it), the rear handrail lowered to match the asked front one (its twin). The rerun found two
// in five of the grid's unasked swings were such changes (tests/vmc/ab/REPORT-2.md): warned of a seesaw nobody
// asked for, the model would undo the asked fix.
func TestABackAndForthMadeWithTheAskedPartIsAsked(t *testing.T) {
	g := vmcTestFrame()
	base := gaPart("Base", [3]float64{0, 0, 0}, [3]float64{16, 2, 1})
	boom := gaPart("Boom", [3]float64{0, 0, 3}, [3]float64{10, 2, 4})
	longer := gaPart("Boom", [3]float64{0, 0, 3}, [3]float64{12, 2, 4})
	under := gaPart("Ram", [3]float64{0, 0, 2}, [3]float64{2, 2, 3}) // under the boom's root, touching it
	low := gaPart("Ram", [3]float64{0, 0, 1}, [3]float64{2, 2, 2})   // dropped onto the base
	words := []string{"", "make the base a little longer", "make the boom 2 m longer"}
	r := gaBackForth(t, []VMCFacts{gaFacts(g, base, boom, under), gaFacts(g, base, boom, low), gaFacts(g, base, longer, under)},
		words, [][]string{nil, {"Base"}, {"Boom"}})
	if bf := gaBackOf(t, r, "Ram"); !bf.Asked || bf.Back != 0 {
		t.Errorf("the ram put back up under the asked boom: %+v", bf)
	}
	if lines := vmcBackForthLines(&g, r, nil); len(lines) != 0 {
		t.Errorf("warned of it: %q", lines)
	}
	if lines := vmcBackForthAskedLines(&g, r); len(lines) != 1 || !strings.HasPrefix(lines[0], "Back and forth, as asked: the cubes around Ram") {
		t.Errorf("as asked: %q", lines)
	}

	front := func(z float64) VMCPart { return gaPart("Handrail_Front", [3]float64{6, 0, z}, [3]float64{8, 2, z + 1}) }
	rear := func(z float64) VMCPart {
		return gaPart("Handrail_Rear", [3]float64{12, 0, z}, [3]float64{14, 2, z + 1})
	}
	words = []string{"", "make the base a little longer", "It renders, but the shape has these problems:\n- k.beam on line 39 floats."}
	r = gaBackForth(t, []VMCFacts{gaFacts(g, base, front(2), rear(2)), gaFacts(g, base, front(2), rear(3)), gaFacts(g, base, front(1), rear(2))},
		words, [][]string{nil, {"Base"}, {"Handrail_Front"}})
	if bf := gaBackOf(t, r, "Handrail_Rear"); !bf.Asked || bf.Back != 0 {
		t.Errorf("the rear rail lowered to match the asked front one: %+v", bf)
	}

	// The same back and forth with nothing asked that it went with is still a warning: the ram dropped again,
	// and the base asked about, untouched.
	words = []string{"", "make the boom 2 m longer", "make the base a little longer"}
	r = gaBackForth(t, []VMCFacts{gaFacts(g, base, boom, low), gaFacts(g, base, longer, under), gaFacts(g, base, longer, low)},
		words, [][]string{nil, {"Boom"}, {"Base"}})
	if bf := gaBackOf(t, r, "Ram"); bf.Asked {
		t.Errorf("the ram dropped again, the base asked about: %+v", bf)
	}
	if lines := vmcBackForthLines(&g, r, nil); len(lines) != 1 || !strings.HasPrefix(lines[0], "BACK AND FORTH: the cubes around Ram") {
		t.Errorf("not warned: %q", lines)
	}
}

// ---------- the request a back and forth quotes ----------

// A back and forth quotes what each version was asked by the list item that says it, not the line that leads
// into the list: the rerun's person names parts by their lines (check.py's "k.beam on line 39"), so every quote
// was "It renders, but the shape has these problems:" (tests/vmc/ab/REPORT-2.md). The requests are the rerun's
// own (excavator run 2).
func TestABackAndForthQuotesTheItemTheRequestAskedFor(t *testing.T) {
	const keep = "\n\nKeep what's right and fix these. Send the whole def build(k): again in one ```python block."
	beam := "It renders, but the shape has these problems:\n- k.beam on line 37 (x 0.2 to 1.4, height 1.1 to 1.2) floats: the nearest part of the rest is k.block on line 7 (x -1.6 to 1.6, height 0.8 to 1.1), 0.09 m away. Make them touch or overlap." + keep
	two := "It renders, but the shape has these problems:\n- k.arm on line 18 (x 0.8 to 5.3, height 1.5 to 4.1) and 4 more joined to it float (its k.hydraulic on line 24 is the closest part): the nearest part of the rest is k.block on line 7 (x -1.6 to 1.6, height 0.8 to 1.1), 0.08 m away. Make them touch or overlap.\n- k.cab on line 14 (x -0.2 to 1.5, height 1.4 to 3.0) floats: the nearest part of the rest is k.block on line 10 (x -1.5 to -0.2, height 1.1 to 1.9), 0.10 m away. Make them touch or overlap." + keep
	sheet := "It renders, but the shape has these problems:\n- Boom and stick: no k.arm or k.arms passes through (2.9, 4) or (5.2, 2.6); the sheet's points are (0.9, 1.6), (2.9, 4), (5.2, 2.6), (5.6, 0.86).\n- Bucket: the sheet says k.bucket(at=(5.6, 0.86), width=1.2, depth=1.1, height=1.1, facing=-1), but line 29 has at=(7.2, 0.3), width=1.2, height=0.8, facing=1." + keep
	counter := "Make the counterweight bigger: from x = -2.9 to about x = -2.0, and up to z = 2.4. Send the whole def build(k): again in one ```python block."
	for _, c := range []struct {
		what, words string
		parts       []string
		want        string
	}{
		{"one item, naming none of the parts", beam, []string{"Handrail_Rear"},
			`"- k.beam on line 37 (x 0.2 to 1.4, height 1.1 to 1.2) floats: the nearest part of the rest is k.block on..."`},
		{"one item, as the brief shows the request", strings.ReplaceAll(beam, "\n", "\u240a"), []string{"Handrail_Rear"},
			`"- k.beam on line 37 (x 0.2 to 1.4, height 1.1 to 1.2) floats: the nearest part of the rest is k.block on..."`},
		{"two items, naming none of the parts", two, []string{"Handrail_Rear"},
			`"- k.arm on line 18 (x 0.8 to 5.3, height 1.5 to... - k.cab on line 14 (x -0.2 to 1.5, height 1.4 to..."`},
		{"two items, one naming the part", two, []string{"Cab"},
			`"- k.cab on line 14 (x -0.2 to 1.5, height 1.4 to 3.0) floats: the nearest part of the rest is k.block on..."`},
		{"the sheet's items, one naming the part", sheet, []string{"Bucket"},
			`"- Bucket: the sheet says k.bucket(at=(5.6, 0.86), width=1.2, depth=1.1, height=1.1, facing=-1), but line..."`},
		{"a sentence naming the part", counter, []string{"Counterweight"},
			`"Make the counterweight bigger: from x = -2.9 to about x = -2.0, and up to z = 2.4."`},
		{"a lead-in naming the part, with its list", "The handrails float:\n- k.beam on line 37 floats.\n- k.beam on line 38 floats.", []string{"Handrail_Rear"},
			`"The handrails float: - k.beam on line 37 floats. - k.beam on line 38 floats."`},
	} {
		got := vmcBackRequest([]VMCRound{{N: 5, Asked: VMCAsked{Words: c.words}}}, 5, c.parts)
		if got != c.want {
			t.Errorf("%s:\n got %s\nwant %s", c.what, got, c.want)
		}
		if strings.Contains(got, "has these problems:") {
			t.Errorf("%s: the lead-in is quoted: %s", c.what, got)
		}
	}
}
