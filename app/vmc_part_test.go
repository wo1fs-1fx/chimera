package main

import (
	"math"
	"slices"
	"strings"
	"testing"
)

// vmcCmpTestPart is a box-shaped part: its middle, its sizes, its origin at its middle, not turned.
func vmcCmpTestPart(name string, mid, dims [3]float64) VMCPart {
	p := VMCPart{Name: name, Type: "MESH", Loc: mid, Rot: [4]float64{1, 0, 0, 0}, Scale: [3]float64{1, 1, 1},
		Dims: dims, Render: true, Geo: "g-" + name, Faces: 6, Verts: 8}
	for i := 0; i < 3; i++ {
		p.Box[0][i], p.Box[1][i] = mid[i]-dims[i]/2, mid[i]+dims[i]/2
	}
	return p
}

// vmcCmpMovedBy is p moved by d, box and origin.
func vmcCmpMovedBy(p VMCPart, d [3]float64) VMCPart {
	p.Loc = vmcCmpAdd(p.Loc, d)
	p.Box[0], p.Box[1] = vmcCmpAdd(p.Box[0], d), vmcCmpAdd(p.Box[1], d)
	return p
}

// vmcCmpTestQuat is a turn of deg degrees about axis.
func vmcCmpTestQuat(axis [3]float64, deg float64) [4]float64 {
	n := vmcCmpLen(axis)
	s := math.Sin(deg * math.Pi / 360)
	return [4]float64{math.Cos(deg * math.Pi / 360), axis[0] / n * s, axis[1] / n * s, axis[2] / n * s}
}

func vmcCmpChangeKinds(cs []VMCChange) string {
	var ks []string
	for _, c := range cs {
		ks = append(ks, c.Kind)
	}
	return strings.Join(ks, " ")
}

func vmcCmpWords(cs []VMCChange) string {
	var ws []string
	for _, c := range cs {
		ws = append(ws, c.Words)
	}
	return strings.Join(ws, "; ")
}

func TestAPartMovedPastItsToleranceIsSaidAndOneUnderItIsnt(t *testing.T) {
	p := vmcCmpTestPart("Cab", [3]float64{1, 0, 1}, [3]float64{1.4, 1.4, 1.6})
	for _, c := range []struct {
		scale, by float64
		moved     bool
	}{
		{2, 0.0009, false}, {2, 0.0011, true}, // a small scene: 1 mm
		{20, 0.0099, false}, {20, 0.0101, true}, // a big one: 0.05% of its size, 10 mm
	} {
		got := vmcPartChanges(p, vmcCmpMovedBy(p, [3]float64{c.by, 0, 0}), c.scale, "m")
		if (len(got) > 0) != c.moved {
			t.Errorf("moved %.4f m in a scene of %.0f m: %q", c.by, c.scale, vmcCmpWords(got))
		}
	}
	got := vmcPartChanges(p, vmcCmpMovedBy(p, [3]float64{0.12, 0, 0}), 10, "m")
	if vmcCmpWords(got) != "moved 0.12 m along +X" || got[0].Kind != "moved" || math.Abs(got[0].Amount-0.12) > 1e-9 {
		t.Errorf("a move along X said %q (%+v)", vmcCmpWords(got), got)
	}
	// The second axis when it's over a third of the first, not when it's under.
	if got := vmcPartChanges(p, vmcCmpMovedBy(p, [3]float64{0.12, 0, -0.05}), 10, "m"); vmcCmpWords(got) != "moved 0.12 m along +X and 0.05 m along -Z" {
		t.Errorf("a move along X and down said %q", vmcCmpWords(got))
	}
	if got := vmcPartChanges(p, vmcCmpMovedBy(p, [3]float64{0.12, 0.03, 0}), 10, "m"); vmcCmpWords(got) != "moved 0.12 m along +X" {
		t.Errorf("a move with a small sideways part said %q", vmcCmpWords(got))
	}
	// A small move keeps its figures.
	if got := vmcPartChanges(p, vmcCmpMovedBy(p, [3]float64{0, 0, -0.004}), 1, "m"); vmcCmpWords(got) != "moved 0.004 m along -Z" {
		t.Errorf("a 4 mm move said %q", vmcCmpWords(got))
	}
}

func TestATurnIsSaidAsAnAngleAboutItsAxis(t *testing.T) {
	p := vmcCmpTestPart("Bucket", [3]float64{0, 0, 1}, [3]float64{1, 1.6, 0.8})
	turned := func(q [4]float64) VMCPart {
		a := p
		a.Rot = q
		return a
	}
	for _, c := range []struct {
		q    [4]float64
		want string
	}{
		{vmcCmpTestQuat([3]float64{0, 0, 1}, 180), "turned 180° about Z"},
		{vmcCmpTestQuat([3]float64{1, 1, 0}, 35), "turned 35° (about a tilted axis)"},
		{vmcCmpTestQuat([3]float64{0, math.Sin(8 * math.Pi / 180), math.Cos(8 * math.Pi / 180)}, 90), "turned 90° about Z"},
		{vmcCmpTestQuat([3]float64{0, math.Sin(12 * math.Pi / 180), math.Cos(12 * math.Pi / 180)}, 90), "turned 90° (about a tilted axis)"},
		{vmcCmpTestQuat([3]float64{0, 1, 0}, 0.6), "turned 0.6° about Y"},
		{vmcCmpTestQuat([3]float64{0, 1, 0}, 0.4), ""},
		{vmcCmpTestQuat([3]float64{1, 0, 0}, -90), "turned 90° about X"},
	} {
		if got := vmcCmpWords(vmcPartChanges(p, turned(c.q), 5, "m")); got != c.want {
			t.Errorf("turned %v: %q, want %q", c.q, got, c.want)
		}
	}
	if a := vmcAngleBetween(vmcCmpTestQuat([3]float64{0, 0, 1}, 30), vmcCmpTestQuat([3]float64{0, 0, 1}, -30)); math.Abs(a-60) > 1e-9 {
		t.Errorf("the angle between +30° and -30° about Z is %v", a)
	}
	if a := vmcAngleBetween([4]float64{1, 0, 0, 0}, [4]float64{-1, 0, 0, 0}); a != 0 {
		t.Errorf("q and -q are %v° apart", a)
	}
}

// A bucket turned 180° about its pin, the pin at one end: its box swings round the pin, but it only turned.
func TestAPartTurnedAboutItsOriginOnlyTurned(t *testing.T) {
	before := vmcCmpTestPart("Bucket", [3]float64{1, 0, 0.5}, [3]float64{2, 1, 1})
	before.Loc = [3]float64{0, 0, 0.5} // the pin
	after := before
	after.Rot = vmcCmpTestQuat([3]float64{0, 0, 1}, 180)
	after.Box = [2][3]float64{{-2, -0.5, 0}, {0, 0.5, 1}}
	for _, geo := range []string{"g-Bucket", ""} { // with its shape's hash, and without one
		b, a := before, after
		b.Geo, a.Geo = geo, geo
		if got := vmcCmpWords(vmcPartChanges(b, a, 5, "m")); got != "turned 180° about Z" {
			t.Errorf("turned about its pin (geo %q): %q", geo, got)
		}
	}
	// Turned and moved: both said.
	moved := vmcCmpMovedBy(after, [3]float64{0, 0, 0.3})
	if got := vmcCmpWords(vmcPartChanges(before, moved, 5, "m")); got != "moved 0.30 m along +Z; turned 180° about Z" {
		t.Errorf("turned about its pin and raised: %q", got)
	}
}

func TestASizeChangePastItsToleranceIsSaid(t *testing.T) {
	p := vmcCmpTestPart("Boom_Body", [3]float64{0, 0, 2}, [3]float64{2.9, 0.4, 0.5})
	resized := func(dims [3]float64) VMCPart { return vmcCmpTestPart("Boom_Body", [3]float64{0, 0, 2}, dims) }
	// 0.5% of 2.9 m is 14.5 mm; of 0.4 m, 2 mm.
	for _, c := range []struct {
		dims [3]float64
		want string
	}{
		{[3]float64{2.9 + 0.0144, 0.4, 0.5}, ""},
		{[3]float64{2.9 + 0.0146, 0.4, 0.5}, "X size 2.900 to 2.915 m"},
		{[3]float64{2.9, 0.4019, 0.5}, ""},
		{[3]float64{2.9, 0.4021, 0.5}, "Y size 0.400 to 0.402 m"},
		{[3]float64{2.6, 0.4, 0.5}, "X size 2.90 to 2.60 m"},
		{[3]float64{2.61, 0.36, 0.45}, "scaled 0.9 times"},
		{[3]float64{2.6, 0.4, 0.4}, "X size 2.90 to 2.60 m, Z size 0.50 to 0.40 m"},
	} {
		got := vmcPartChanges(p, resized(c.dims), 10, "m")
		if vmcCmpWords(got) != c.want {
			t.Errorf("resized to %v: %q, want %q", c.dims, vmcCmpWords(got), c.want)
		}
	}
	if got := vmcPartChanges(p, resized([3]float64{2.61, 0.36, 0.45}), 10, "m"); len(got) != 1 || math.Abs(got[0].Amount-0.9) > 1e-9 {
		t.Errorf("scaled 0.9 times gave the amount %+v", got)
	}
	// Shortened at its tip, its other end where it was: resized, not moved.
	short := p
	short.Box[1][0] -= 0.3
	short.Dims[0] = 2.6
	if got := vmcCmpWords(vmcPartChanges(p, short, 10, "m")); got != "X size 2.90 to 2.60 m" {
		t.Errorf("shortened at its tip: %q", got)
	}
	// Grown at one end, its other end a hair off and the box a hair sideways: noise on two axes doesn't add up
	// to a move.
	grown := p
	grown.Box[1][0] += 0.3
	grown.Box[0][0] += 0.0009
	grown.Dims[0] = 2.9 + 0.3 - 0.0009
	grown.Box[0][1] += 0.0006
	grown.Box[1][1] += 0.0006
	if got := vmcCmpWords(vmcPartChanges(p, grown, 2, "m")); got != "X size 2.90 to 3.20 m" {
		t.Errorf("grown at one end, a hair off elsewhere: %q", got)
	}
	// A box twice as long both ways is scaled, not moved.
	if got := vmcCmpChangeKinds(vmcPartChanges(p, resized([3]float64{5.8, 0.8, 1}), 10, "m")); got != "resized" {
		t.Errorf("doubled about its middle: %q", got)
	}
}

// A long part turned a quarter turn has its box's sides swapped: that alone isn't a change of size.
func TestATurnedPartIsntResizedByItsBox(t *testing.T) {
	before := vmcCmpTestPart("Blade", [3]float64{0, 0, 0.5}, [3]float64{4, 1, 0.5})
	turned := func(boxDims, dims [3]float64, geo string) VMCPart {
		a := vmcCmpTestPart("Blade", [3]float64{0, 0, 0.5}, boxDims)
		a.Rot, a.Dims, a.Geo = vmcCmpTestQuat([3]float64{0, 0, 1}, 90), dims, geo
		return a
	}
	b := before
	b.Geo = ""
	// Its sizes as Blender gives them, along its own axes: a turn leaves them alone.
	if got := vmcCmpWords(vmcPartChanges(b, turned([3]float64{1, 4, 0.5}, [3]float64{4, 1, 0.5}, ""), 10, "m")); got != "turned 90° about Z" {
		t.Errorf("a quarter turn, its own sizes given: %q", got)
	}
	if got := vmcCmpWords(vmcPartChanges(b, turned([3]float64{1, 3, 0.5}, [3]float64{3, 1, 0.5}, ""), 10, "m")); got != "turned 90° about Z; own X size 4.00 to 3.00 m" {
		t.Errorf("turned and shortened, its own sizes given: %q", got)
	}
	// Its sizes as its box's: the turned box says it.
	if got := vmcCmpWords(vmcPartChanges(b, turned([3]float64{1, 4, 0.5}, [3]float64{1, 4, 0.5}, ""), 10, "m")); got != "turned 90° about Z" {
		t.Errorf("a quarter turn, its box's sizes: %q", got)
	}
	if got := vmcCmpWords(vmcPartChanges(b, turned([3]float64{1, 3, 0.5}, [3]float64{1, 3, 0.5}, ""), 10, "m")); got != "turned 90° about Z; Y size 4.00 to 3.00 m" {
		t.Errorf("turned and shortened, its box's sizes: %q", got)
	}
	// The same shape (its hash): the scale says how much bigger, along its own axes.
	b.Geo = "g"
	a := turned([3]float64{1, 3, 0.5}, [3]float64{1, 3, 0.5}, "g")
	a.Scale = [3]float64{0.75, 1, 1}
	if got := vmcCmpWords(vmcPartChanges(b, a, 10, "m")); got != "turned 90° about Z; scaled 0.75 times along its own X" {
		t.Errorf("turned and shortened by its scale: %q", got)
	}
	if got := vmcCmpWords(vmcPartChanges(b, turned([3]float64{1, 4, 0.5}, [3]float64{1, 4, 0.5}, "g"), 10, "m")); got != "turned 90° about Z" {
		t.Errorf("a quarter turn, the same shape: %q", got)
	}
}

// A tilted part made shorter along its length is said by its own sizes, not its box's.
func TestATiltedPartsLengthIsItsOwn(t *testing.T) {
	q := vmcCmpTestQuat([3]float64{0, 1, 0}, -30)
	boom := vmcCmpTestPart("Boom_Body", [3]float64{1.25, 0, 2.7}, [3]float64{2.6, 0.4, 1.6}) // its box, tilted
	boom.Rot, boom.Dims, boom.Geo = q, [3]float64{2.9, 0.4, 0.4}, "g1"
	short := boom
	short.Box[1][0], short.Box[1][2] = short.Box[1][0]-0.26, short.Box[1][2]-0.15 // the tip comes in, the pin stays
	short.Dims, short.Geo = [3]float64{2.6, 0.4, 0.4}, "g2"
	if got := vmcCmpWords(vmcPartChanges(boom, short, 10, "m")); got != "own X size 2.90 to 2.60 m" {
		t.Errorf("a tilted boom made shorter: %q", got)
	}
}

func TestAPartReshapedInPlaceIsSaidSo(t *testing.T) {
	p := vmcCmpTestPart("Counterweight", [3]float64{-2, 0, 1}, [3]float64{0.8, 2, 1})
	r := p
	r.Geo = "g-rounder"
	if got := vmcCmpWords(vmcPartChanges(p, r, 10, "m")); got != "reshaped in place" {
		t.Errorf("reshaped in place: %q", got)
	}
	r.Faces = 1204
	p.Faces = 1180
	if got := vmcCmpWords(vmcPartChanges(p, r, 10, "m")); got != "reshaped in place (1,204 faces, was 1,180)" {
		t.Errorf("reshaped with more faces: %q", got)
	}
	// Moved by its vertices (a script's part, its origin left at 0): the new shape is the move, not a reshape...
	m := vmcCmpMovedBy(p, [3]float64{0.5, 0, 0})
	m.Loc = p.Loc
	m.Geo = "g-moved"
	if got := vmcCmpWords(vmcPartChanges(p, m, 10, "m")); got != "moved 0.50 m along +X" {
		t.Errorf("moved by its vertices: %q", got)
	}
	// ...unless it has more faces now.
	m.Faces = 1300
	if got := vmcCmpWords(vmcPartChanges(p, m, 10, "m")); got != "moved 0.50 m along +X; reshaped (1,300 faces, was 1,180)" {
		t.Errorf("moved and with more faces: %q", got)
	}
}

func TestAPartsPaintModifiersAndVisibilityAreSaid(t *testing.T) {
	p := vmcCmpTestPart("Cab", [3]float64{0, 0, 2}, [3]float64{1.4, 1.4, 1.6})
	p.Mats, p.MatHash, p.ModHash = []string{"Paint_Yellow"}, "m1", "d1"
	for _, c := range []struct {
		change func(*VMCPart)
		want   string
	}{
		{func(a *VMCPart) { a.Mats, a.MatHash = []string{"Paint_Orange"}, "m2" }, "repainted: Paint_Yellow to Paint_Orange"},
		{func(a *VMCPart) { a.MatHash = "m3" }, "repainted (its materials' settings changed)"},
		{func(a *VMCPart) { a.ModHash = "d2" }, "modifiers changed"},
		{func(a *VMCPart) { a.ModHash = "" }, "modifiers removed"},
		{func(a *VMCPart) { a.Render = false }, "hidden"},
	} {
		a := p
		c.change(&a)
		if got := vmcCmpWords(vmcPartChanges(p, a, 10, "m")); got != c.want {
			t.Errorf("got %q, want %q", got, c.want)
		}
	}
	hidden := p
	hidden.Render = false
	if got := vmcCmpWords(vmcPartChanges(hidden, p, 10, "m")); got != "shown again" {
		t.Errorf("shown again: %q", got)
	}
	if got := vmcPartChanges(p, p, 10, "m"); len(got) != 0 {
		t.Errorf("an unchanged part has changes: %+v", got)
	}
}

func TestAMirroredPartIsSaidMirroredNotTurned(t *testing.T) {
	p := vmcCmpTestPart("Cab_Door_L", [3]float64{0.5, 0.7, 1.4}, [3]float64{0.8, 0.05, 1.2})
	// As Blender decomposes a mirrored part's matrix: all three scales below zero and a half turn about the
	// mirrored axis of its own.
	m := p
	m.Scale = [3]float64{-1, -1, -1}
	m.Rot = [4]float64{0, 1, 0, 0}
	if got := vmcCmpWords(vmcPartChanges(p, m, 10, "m")); got != "mirrored along its own X" {
		t.Errorf("mirrored as Blender decomposes it: %q", got)
	}
	// Turned 30° about Z first, then mirrored along its own X: still only mirrored.
	pt := p
	pt.Rot = vmcCmpTestQuat([3]float64{0, 0, 1}, 30)
	mt := pt
	mt.Scale = [3]float64{-1, -1, -1}
	mt.Rot = vmcCmpQuatMul(pt.Rot, [4]float64{0, 1, 0, 0})
	mt.Geo, pt.Geo = "g", "g"
	if got := vmcCmpWords(vmcPartChanges(pt, mt, 10, "m")); got != "mirrored along its own X" {
		t.Errorf("a turned part mirrored: %q", got)
	}
	// As a scale of its own says it: one axis below zero.
	s := p
	s.Scale = [3]float64{1, -1, 1}
	if got := vmcCmpWords(vmcPartChanges(p, s, 10, "m")); got != "mirrored along its own Y" {
		t.Errorf("mirrored by its scale: %q", got)
	}
}

func TestAPageLandmarksChangesAreSaidInPixels(t *testing.T) {
	h1 := VMCPart{Name: "#hero > h1", Type: "h1", Box: [2][3]float64{{100, 200, 0}, {900, 280, 0}}, Dims: [3]float64{800, 80, 0},
		Rot: [4]float64{1, 0, 0, 0}, Scale: [3]float64{1, 1, 1}, Render: true, Text: "Fresh bread every morning", TextHash: "t1",
		Font: "Inter 48px 700", Color: "#111111", Bg: "#ffffff"}
	moved := h1
	moved.Box[0][1], moved.Box[1][1] = 240, 320
	if got := vmcPartChanges(h1, moved, 1440, "px"); vmcCmpWords(got) != "moved 40 px down" || got[0].Amount != 40 {
		t.Errorf("moved down: %q", vmcCmpWords(got))
	}
	both := h1
	both.Box[0][0], both.Box[1][0] = 88, 888
	both.Box[0][1], both.Box[1][1] = 240, 320
	if got := vmcCmpWords(vmcPartChanges(h1, both, 1440, "px")); got != "moved 40 px down and 12 px left" {
		t.Errorf("moved down and left: %q", got)
	}
	nudge := h1
	nudge.Box[0][1], nudge.Box[1][1] = 202, 282
	if got := vmcPartChanges(h1, nudge, 1440, "px"); len(got) != 0 {
		t.Errorf("2 px is noise: %q", vmcCmpWords(got))
	}
	nudge.Box[0][1], nudge.Box[1][1] = 203, 283
	if got := vmcCmpWords(vmcPartChanges(h1, nudge, 1440, "px")); got != "moved 3 px down" {
		t.Errorf("3 px is a move: %q", got)
	}
	// Taller at the bottom: resized, not moved.
	taller := h1
	taller.Box[1][1] = 296
	if got := vmcCmpWords(vmcPartChanges(h1, taller, 1440, "px")); got != "height 80 to 96 px" {
		t.Errorf("taller: %q", got)
	}
	styled := h1
	styled.Font, styled.Color = "Inter 56px 700", "#222222"
	if got := vmcCmpWords(vmcPartChanges(h1, styled, 1440, "px")); got != "restyled: font Inter 48px 700 to Inter 56px 700, colour #111111 to #222222" {
		t.Errorf("restyled: %q", got)
	}
	texted := h1
	texted.Text, texted.TextHash = `Bread "fresh" at dawn`, "t2"
	if got := vmcCmpWords(vmcPartChanges(h1, texted, 1440, "px")); got != `text now "Bread 'fresh' at dawn"` {
		t.Errorf("retexted: %q", got)
	}
}

func TestAChildThatOnlyWentAlongWithItsParentDidNothingItself(t *testing.T) {
	boom := vmcCmpTestPart("Boom", [3]float64{1, 0, 2}, [3]float64{3, 0.4, 0.4})
	boom.Loc = [3]float64{-0.5, 0, 2} // its pin
	arm := vmcCmpTestPart("Arm", [3]float64{3, 0, 2}, [3]float64{1.4, 0.3, 0.3})
	arm.Parent = "Boom"
	arm.Loc = [3]float64{2.5, 0, 2}
	// The boom turns 90° about Y about its pin: the arm goes with it.
	q := vmcCmpTestQuat([3]float64{0, 1, 0}, -90)
	boom2 := boom
	boom2.Rot = q
	boom2.Box = [2][3]float64{{-0.7, -0.2, 2}, {-0.3, 0.2, 5}}
	arm2 := arm
	arm2.Rot = q
	arm2.Loc = [3]float64{-0.5, 0, 5}
	arm2.Box = [2][3]float64{{-0.65, -0.15, 4.8}, {-0.35, 0.15, 6.2}}
	if got := vmcRelativeChanges(arm, arm2, boom, boom2, 10, "m"); len(got) != 0 {
		t.Errorf("the arm only went along: %q", vmcCmpWords(got))
	}
	if !vmcCarriedBy(boom, boom2, 10, "m") || vmcCarriedBy(boom, boom, 10, "m") {
		t.Error("whether the boom carried its children")
	}
	// The arm also turned 10° more about Y itself.
	arm3 := arm2
	arm3.Rot = vmcCmpQuatMul(vmcCmpTestQuat([3]float64{0, 1, 0}, -10), q)
	if got := vmcCmpWords(vmcRelativeChanges(arm, arm3, boom, boom2, 10, "m")); !strings.HasPrefix(got, "turned 10° about Y relative to Boom") {
		t.Errorf("the arm turned itself: %q", got)
	}
}

func TestTheSceneScaleIsTheRenderedPartsDiagonal(t *testing.T) {
	f := VMCFacts{Units: "m", Parts: []VMCPart{
		vmcCmpTestPart("A", [3]float64{0, 0, 0}, [3]float64{2, 2, 2}),
		vmcCmpTestPart("B", [3]float64{3, 0, 0}, [3]float64{2, 2, 2}),
	}}
	hidden := vmcCmpTestPart("Far", [3]float64{100, 0, 0}, [3]float64{1, 1, 1})
	hidden.Render = false
	f.Parts = append(f.Parts, hidden)
	if got, want := vmcSceneScale(f), math.Sqrt(5*5+2*2+2*2); math.Abs(got-want) > 1e-9 {
		t.Errorf("the scene's scale is %v, want %v", got, want)
	}
	page := VMCFacts{Units: "px", Parts: []VMCPart{{Box: [2][3]float64{{0, 0, 0}, {1440, 300, 0}}}}}
	if got := vmcSceneScale(page); got != 1440 {
		t.Errorf("a page's scale is %v", got)
	}
}

func TestAChangeSaysItsNumbersPlainly(t *testing.T) {
	for _, c := range []struct{ got, want string }{
		{vmcCmpMetres(0.12), "0.12"}, {vmcCmpMetres(2.6), "2.60"}, {vmcCmpMetres(0.004), "0.004"}, {vmcCmpMetres(0.05), "0.05"}, {vmcCmpMetres(0.0011), "0.0011"}, {vmcCmpMetres(0.015), "0.015"},
		{vmcCmpFactor(0.9), "0.9"}, {vmcCmpFactor(1.25), "1.25"}, {vmcCmpFactor(1.004), "1.004"},
		{vmcCmpDegrees(180), "180°"}, {vmcCmpDegrees(0.6), "0.6°"}, {vmcCmpCount(12400), "12,400"}, {vmcCmpCount(7), "7"},
	} {
		if c.got != c.want {
			t.Errorf("%q, want %q", c.got, c.want)
		}
	}
	if a, b := vmcCmpMetresPair(2.9, 2.915); a != "2.900" || b != "2.915" {
		t.Errorf("a pair of lengths: %s, %s", a, b)
	}
}

// A backdrop is left out of the scene's size: the machine kit's 600 m ground, a sky round everything. A flat
// part of the subject itself (a blade, a sign) stays in, and in a scene of only flat parts none is a backdrop.
func TestABackdropIsLeftOutOfTheScenesSize(t *testing.T) {
	machine := []VMCPart{
		vmcCmpTestPart("Body", [3]float64{0, 0, 1}, [3]float64{4, 2, 2}),
		vmcCmpTestPart("Blade", [3]float64{2.5, 0, 0.5}, [3]float64{0.02, 2.4, 0.8}), // flat, but the machine's
	}
	want := vmcSceneScale(VMCFacts{Units: "m", Parts: machine})
	ground := vmcCmpTestPart("ground", [3]float64{0, 0, 0}, [3]float64{600, 600, 0})
	sky := vmcCmpTestPart("Sky", [3]float64{0, 0, 0}, [3]float64{900, 900, 900})
	for name, extra := range map[string][]VMCPart{"a ground": {ground}, "a sky": {sky}, "both": {ground, sky}} {
		f := VMCFacts{Units: "m", Parts: append(slices.Clone(machine), extra...)}
		if got := vmcSceneScale(f); math.Abs(got-want) > 1e-9 {
			t.Errorf("with %s the scene's size is %.1f m, want the machine's %.2f m", name, got, want)
		}
	}
	if want < 4.5 || want > 5.5 {
		t.Errorf("the machine with its blade is %.2f m", want)
	}
	// Only flat parts (panels): all of them.
	panels := VMCFacts{Units: "m", Parts: []VMCPart{
		vmcCmpTestPart("Panel_A", [3]float64{0, 0, 0}, [3]float64{2, 2, 0}),
		vmcCmpTestPart("Panel_B", [3]float64{50, 0, 0}, [3]float64{2, 2, 0}),
	}}
	if got := vmcSceneScale(panels); got < 50 {
		t.Errorf("a scene of panels is %.1f m", got)
	}
}

// A move is judged against the part's own size too: in a scene of a kilometre, a 3 m boom moved 35 cm moved,
// though half a per mille of the scene is 50 cm. A small part never gets under a millimetre.
func TestAMoveIsJudgedAgainstThePartsOwnSizeToo(t *testing.T) {
	boom := vmcCmpTestPart("Boom_Body", [3]float64{1.5, 0, 2.2}, [3]float64{2.9, 0.4, 0.5})
	if got := vmcCmpWords(vmcPartChanges(boom, vmcCmpMovedBy(boom, [3]float64{0.35, 0, 0}), 1000, "m")); got != "moved 0.35 m along +X" {
		t.Errorf("a 35 cm move in a scene of 1 km: %q", got)
	}
	// 1.4 cm is under half a percent of the boom (2.96 m: 1.5 cm): noise even here.
	if got := vmcPartChanges(boom, vmcCmpMovedBy(boom, [3]float64{0.014, 0, 0}), 1000, "m"); len(got) != 0 {
		t.Errorf("a 1.4 cm move of a 3 m boom: %q", vmcCmpWords(got))
	}
	bolt := vmcCmpTestPart("Bolt", [3]float64{0, 0, 0}, [3]float64{0.02, 0.02, 0.05})
	if got := vmcPartChanges(bolt, vmcCmpMovedBy(bolt, [3]float64{0.0008, 0, 0}), 10, "m"); len(got) != 0 {
		t.Errorf("0.8 mm: %q", vmcCmpWords(got))
	}
	if got := vmcCmpWords(vmcPartChanges(bolt, vmcCmpMovedBy(bolt, [3]float64{0.002, 0, 0}), 10, "m")); got != "moved 0.002 m along +X" {
		t.Errorf("a bolt moved 2 mm: %q", got)
	}
	// What carries a part's children is judged the same way.
	if !vmcCarriedBy(boom, vmcCmpMovedBy(boom, [3]float64{0.35, 0, 0}), 1000, "m") {
		t.Error("a boom moved 35 cm in a big scene didn't carry its children")
	}
}
