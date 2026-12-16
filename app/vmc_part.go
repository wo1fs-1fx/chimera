package main

// The one comparison of a part's two states (two rounds, or its settled state and now): what changed, by how
// much, in words a person would use. Comparing a round with the one it's compared with (vmc_diff.go) and
// checking a settlement (vmc_settle.go) both use it, so the two never disagree about what counts as a
// change. The tolerances keep render noise out and real edits in.
//
// What a part's facts are taken to mean (docs/vmc-build.md, and vmc_render.py's measuring: matrix_world
// decomposed): Box is the evaluated geometry's box in the world (or on the page), Rot the world orientation,
// Loc where its origin is in the world and Scale its world scale (a mirrored part's as Blender decomposes it:
// all three below zero and a half turn). Dims are its own sizes along its own axes, as Blender's dimensions
// are, so a turn doesn't change them; when a renderer gives its box's sizes instead, the box is used. Moves
// and shapes are judged from the box and the shape's hash (Geo) first, since a script often builds a part
// from vertices placed in the world with its origin left at 0, 0, 0; the origin and the orientation are used
// where the box can't say (a part that turned).

import (
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
)

const (
	vmcPartMoveMin     = 0.001  // metres: smaller moves are noise
	vmcPartMoveFrac    = 0.0005 // of the scene's size
	vmcPartMoveOwnFrac = 0.005  // ...and never more than this share of the part's own size
	vmcPartTurnMin     = 0.5    // degrees
	vmcPartSizeMin     = 0.001  // metres
	vmcPartSizeFrac    = 0.005  // of the part's own size
	vmcPartPixMin      = 2.0    // page pixels
	vmcCmpPartAxisNear = 10.0   // degrees: a turn's axis this close to X, Y or Z is named
	// A box isn't turned with its part: after a turn that isn't a quarter turn about X, Y or Z, an odd shape's
	// box can have its middle somewhere else by itself. Where only the box can say whether such a part also
	// moved, a move under this share of its size isn't called one.
	vmcCmpPartOddSlack = 0.25
	// A backdrop (a ground, a floor, a sky round everything) is left out of the scene's size: a flat part, or
	// one round all the rest, whose longest side is more than this many times the rest's size. The machine
	// kit's ground is 600 m across under a machine of a few metres.
	vmcBackdropTimes = 4.0
	vmcFlatShare     = 0.01 // a part whose thinnest side is under this share of its longest is flat
)

// vmcSceneScale is what a move is judged against: the diagonal of everything that renders, less a backdrop
// (vmcSceneBox: round 0's too, which f holds), in metres, or a page's width in pixels.
func vmcSceneScale(f VMCFacts) float64 {
	if f.Units == "px" {
		w := 0.0
		for _, p := range f.Parts {
			w = math.Max(w, p.Box[1][0])
		}
		return math.Max(w, 1)
	}
	box, ok := vmcSceneBox(f)
	if !ok {
		return 1
	}
	return math.Max(vmcCmpLen(vmcCmpSub(box[1], box[0])), 0.001)
}

// vmcCompareScale is the one scene size two rounds are compared with, by the comparison and by settling
// alike: the bigger of the two (a round whose facts weren't read counts for nothing).
func vmcCompareScale(prev, cur VMCFacts) float64 {
	if len(prev.Parts) == 0 {
		return vmcSceneScale(cur)
	}
	return math.Max(vmcSceneScale(prev), vmcSceneScale(cur))
}

// vmcSceneBox is the box round everything that renders, in the world, less its backdrops: a ground plane
// or a floor (flat) or a sky (round all the rest) far bigger than the rest, and those round 0 left out
// (vmcSubjectParts). Judged against a 600 m ground, a 35 cm move of a 3 m boom was "noise"; and the views
// would frame the ground, not the machine. With every part flat (a scene of panels), none is a backdrop.
func vmcSceneBox(f VMCFacts) ([2][3]float64, bool) {
	_, keep := vmcSubjectParts(f)
	if len(keep) == 0 {
		return [2][3]float64{}, false
	}
	return vmcUnionBox(keep), true
}

// vmcBackdrops are the names of f's backdrops: the parts that render that vmcSceneBox leaves out.
func vmcBackdrops(f VMCFacts) map[string]bool {
	all, keep := vmcSubjectParts(f)
	in := map[string]bool{}
	for _, p := range keep {
		in[p.Name] = true
	}
	out := map[string]bool{}
	for _, p := range all {
		if !in[p.Name] {
			out[p.Name] = true
		}
	}
	return out
}

// vmcSubjectParts are the parts that render with a box, and of them the subject's own, in vmcSceneParts'
// order: its kept ones, less those f holds out (f.held: the parts round 0 left out, a floor, a sky round all the
// rest) while they're still bigger than the rest, their longest side over the diagonal of the box round what's
// left, whatever their shape: a ground made into a hill stays out. Left to the rule each round, a 30 m ground
// came in once the machine on it grew past a quarter of the ground's size: the comparison then judged moves
// against 42.6 m instead of 7.8 m, settling stopped taking the ground for a backdrop, and the cube grid reached
// across 242 blocks and wasn't measured again (test 4, Dec 15 2026). A held part renamed is a new part here, the rule's to
// judge, and one no bigger than the rest (its name given to a part of the work, the ground gone) is the
// subject's. The cube grid takes the same parts (vmc_render.py's subject_parts, on the same numbers).
func vmcSubjectParts(f VMCFacts) (all, keep []VMCPart) {
	all, keep = vmcSceneParts(f)
	out := map[string]bool{}
	var rest []VMCPart
	for _, p := range keep {
		if slices.Contains(f.held, p.Name) {
			out[p.Name] = true
		} else {
			rest = append(rest, p)
		}
	}
	if len(out) == 0 {
		return all, keep
	}
	size := 0.0
	if len(rest) > 0 {
		size = vmcBoxDiag(vmcUnionBox(rest))
	}
	return all, slices.DeleteFunc(slices.Clone(keep), func(p VMCPart) bool { return out[p.Name] && vmcBoxLongest(p.Box) > size })
}

// vmcSceneParts are the parts that render with a box, and of them the subject's own (all less its backdrops),
// by the rule alone: a round on its own (vmcSubjectParts holds out round 0's too).
func vmcSceneParts(f VMCFacts) (all, keep []VMCPart) {
	var solid []VMCPart
	for _, p := range f.Parts {
		if !p.Render || !vmcCmpHasBox(p) {
			continue
		}
		all = append(all, p)
		if !vmcFlatPart(p) {
			solid = append(solid, p)
		}
	}
	if len(all) == 0 || len(solid) == 0 {
		return all, all
	}
	// The biggest solid part that holds all the other solid ones and dwarfs them is a sky.
	if len(solid) > 1 {
		big := 0
		for i, p := range solid {
			if vmcBoxDiag(p.Box) > vmcBoxDiag(solid[big].Box) {
				big = i
			}
		}
		rest := append(append([]VMCPart(nil), solid[:big]...), solid[big+1:]...)
		in := vmcUnionBox(rest)
		if vmcBoxHolds(solid[big].Box, in) && vmcBoxLongest(solid[big].Box) > vmcBackdropTimes*vmcBoxDiag(in) {
			solid = rest
		}
	}
	core := vmcUnionBox(solid)
	keep = solid
	for _, p := range all {
		if vmcFlatPart(p) && vmcBoxLongest(p.Box) <= vmcBackdropTimes*math.Max(vmcBoxDiag(core), 0.001) {
			keep = append(keep, p) // a flat part of the subject itself: a panel, a sign, a blade
		}
	}
	return all, keep
}

// vmcFlatPart says whether a part's box is flat: its thinnest side under vmcFlatShare of its longest.
func vmcFlatPart(p VMCPart) bool {
	d := vmcCmpBoxDims(p)
	thin, long := math.Min(d[0], math.Min(d[1], d[2])), vmcBoxLongest(p.Box)
	return long > 0 && thin <= vmcFlatShare*long
}

func vmcUnionBox(parts []VMCPart) [2][3]float64 {
	lo := [3]float64{math.Inf(1), math.Inf(1), math.Inf(1)}
	hi := [3]float64{math.Inf(-1), math.Inf(-1), math.Inf(-1)}
	for _, p := range parts {
		for i := 0; i < 3; i++ {
			lo[i] = math.Min(lo[i], p.Box[0][i])
			hi[i] = math.Max(hi[i], p.Box[1][i])
		}
	}
	return [2][3]float64{lo, hi}
}

func vmcBoxDiag(b [2][3]float64) float64 { return vmcCmpLen(vmcCmpSub(b[1], b[0])) }

func vmcBoxLongest(b [2][3]float64) float64 {
	d := vmcCmpSub(b[1], b[0])
	return math.Max(d[0], math.Max(d[1], d[2]))
}

// vmcBoxHolds says whether box a holds box b.
func vmcBoxHolds(a, b [2][3]float64) bool {
	for i := 0; i < 3; i++ {
		if b[0][i] < a[0][i] || b[1][i] > a[1][i] {
			return false
		}
	}
	return true
}

// vmcMoveTol is how far a part may move and not have moved: a measuring's noise, which grows with the
// scene (vmcPartMoveFrac of scale), but never more than half a percent of the part's own size (a 35 cm
// move of a 3 m boom is a move, however big the scene), and never under a millimetre.
func vmcMoveTol(scale float64, states ...VMCPart) float64 {
	tol := vmcPartMoveFrac * scale
	size := 0.0
	for _, p := range states {
		if vmcCmpHasBox(p) {
			size = math.Max(size, vmcBoxDiag(p.Box))
		} else {
			size = math.Max(size, vmcCmpLen(p.Dims))
		}
	}
	if size > 0 {
		tol = math.Min(tol, vmcPartMoveOwnFrac*size)
	}
	return math.Max(vmcPartMoveMin, tol)
}

// vmcAngleBetween is the angle in degrees between two orientations (quaternions w, x, y, z): 0 to 180.
func vmcAngleBetween(a, b [4]float64) float64 {
	na, nb := vmcQuatLen(a), vmcQuatLen(b)
	if na == 0 || nb == 0 {
		return 0
	}
	dot := (a[0]*b[0] + a[1]*b[1] + a[2]*b[2] + a[3]*b[3]) / (na * nb)
	dot = math.Min(1, math.Abs(dot))
	return 2 * math.Acos(dot) * 180 / math.Pi
}

func vmcSq(x float64) float64 { return x * x }

func vmcQuatLen(q [4]float64) float64 {
	return math.Sqrt(q[0]*q[0] + q[1]*q[1] + q[2]*q[2] + q[3]*q[3])
}

// vmcTurnAxis names the world axis a part turned about, from its two orientations: "Z" when the turn's axis
// is within 10 degrees of Z, "" when it's tilted (or there's no turn).
func vmcTurnAxis(before, after [4]float64) string {
	r := vmcCmpQuatMul(vmcCmpQuatUnit(after), vmcCmpQuatConj(vmcCmpQuatUnit(before)))
	return vmcCmpNamedAxis([3]float64{r[1], r[2], r[3]})
}

// vmcCmpNamedAxis is "X", "Y" or "Z" when v lies within vmcCmpPartAxisNear degrees of that axis (either way), else "".
func vmcCmpNamedAxis(v [3]float64) string {
	n := vmcCmpLen(v)
	if n < 1e-9 {
		return ""
	}
	for i, name := range [3]string{"X", "Y", "Z"} {
		if math.Abs(v[i])/n >= math.Cos(vmcCmpPartAxisNear*math.Pi/180) {
			return name
		}
	}
	return ""
}

// vmcPartChanges says what changed between a part's two states. units is "m" for Blender parts and "px" for a
// page's landmarks; scale is vmcSceneScale of the facts they come from.
func vmcPartChanges(before, after VMCPart, scale float64, units string) []VMCChange {
	if units == "px" {
		return vmcCmpPageChanges(before, after)
	}
	motion := vmcCmpMotion(before, true, after, scale, "", vmcCmpOwnDims(before, after))
	out := vmcCmpShownOrHidden(before, after)
	out = append(out, motion...)
	return append(out, vmcCmpLookChanges(before, after, len(motion) > 0)...)
}

// vmcRelativeChanges is what a part did itself while its parent moved, turned or was scaled: its changes as
// they'd be had it only gone along with the parent (none when it only went along). parentBefore and
// parentAfter are the parent's two states. Settling uses it too: a part that only went along with its parent
// hasn't changed itself.
func vmcRelativeChanges(before, after, parentBefore, parentAfter VMCPart, scale float64, units string) []VMCChange {
	t, ok := vmcCmpPartXform(parentBefore, parentAfter, units)
	if !ok {
		return vmcPartChanges(before, after, scale, units)
	}
	carried, exact := vmcCmpCarry(before, t)
	out := vmcCmpShownOrHidden(before, after)
	if units == "px" {
		// A landmark its section took along: where it went from there, and its own style and words (Blender's
		// shape, paint and modifiers mean nothing on a page, and a button recoloured inside a moved section
		// was said only to have moved with it).
		out = append(out, vmcCmpPageMotion(carried, after)...)
		return append(out, vmcCmpPageStyle(before, after)...)
	}
	motion := vmcCmpMotion(carried, exact, after, scale, parentAfter.Name, vmcCmpOwnDims(before, after))
	out = append(out, motion...)
	return append(out, vmcCmpLookChanges(before, after, len(motion) > 0)...)
}

// vmcCarriedBy says whether parentBefore to parentAfter moved, turned or scaled the parent (so its children
// went along), past the tolerances.
func vmcCarriedBy(parentBefore, parentAfter VMCPart, scale float64, units string) bool {
	t, ok := vmcCmpPartXform(parentBefore, parentAfter, units)
	if !ok {
		return false
	}
	if units == "px" {
		return math.Hypot(t.move[0], t.move[1]) > vmcPartPixMin
	}
	tol := vmcMoveTol(scale, parentBefore, parentAfter)
	if vmcCmpLen(vmcCmpSub(t.loc1, t.loc0)) > tol {
		return true
	}
	if vmcAngleBetween(parentBefore.Rot, parentAfter.Rot) > vmcPartTurnMin {
		return true
	}
	for i := 0; i < 3; i++ {
		for j := 0; j < 3; j++ {
			want := 0.0
			if i == j {
				want = 1
			}
			if math.Abs(t.a[i][j]-want) > vmcPartSizeFrac {
				return true
			}
		}
	}
	return false
}

// ---------- Blender parts ----------

// vmcCmpMotion is how a part moved, turned, was resized or mirrored: from exp (its state before, or where it
// would be had it only gone along with its parent: exact says exp's box is the true one) to after. rel names
// the parent the changes are relative to ("" for none). ownDims says the parts' Dims are their own sizes
// (along their own axes, as Blender's dimensions are), which a turn doesn't change.
func vmcCmpMotion(exp VMCPart, exact bool, after VMCPart, scale float64, rel string, ownDims bool) []VMCChange {
	var out []VMCChange
	add := func(kind, words string, amount float64) {
		if rel != "" {
			words += " relative to " + rel
		}
		out = append(out, VMCChange{Part: after.Name, Kind: kind, Words: words, Amount: amount})
	}
	qe, qa := vmcCmpQuatUnit(exp.Rot), vmcCmpQuatUnit(after.Rot)
	se, sa := vmcCmpScaleOf(exp), vmcCmpScaleOf(after)

	// Mirrored: its scale's sign turned over. Blender gives a mirrored part's world matrix as all three scales
	// below zero and a half turn about the mirrored axis, so that half turn isn't a turn of its own.
	mirrored, axis := false, ""
	if dete, deta := se[0]*se[1]*se[2], sa[0]*sa[1]*sa[2]; dete*deta < 0 {
		mirrored = true
		var flipped []int
		for i := 0; i < 3; i++ {
			if se[i]*sa[i] < 0 {
				flipped = append(flipped, i)
			}
		}
		if len(flipped) == 1 {
			axis = [3]string{"X", "Y", "Z"}[flipped[0]]
		} else if own := vmcCmpQuatMul(vmcCmpQuatConj(qe), qa); vmcAngleBetween([4]float64{1, 0, 0, 0}, own) > 180-vmcCmpPartAxisNear {
			if name := vmcCmpNamedAxis([3]float64{own[1], own[2], own[3]}); name != "" {
				axis = name
				var half [4]float64 // a half turn about its own axis
				half[strings.Index("XYZ", name)+1] = 1
				qe = vmcCmpQuatMul(qe, half) // what it would be had it only been mirrored
			}
		}
	}
	if mirrored {
		words := "mirrored"
		if axis != "" {
			words += " along its own " + axis
		}
		add("mirrored", words, 0)
	}

	turn := vmcAngleBetween(qe, qa)
	turned := turn > vmcPartTurnMin
	scaled := false
	for i := 0; i < 3; i++ {
		if r := math.Abs(sa[i]) / math.Max(math.Abs(se[i]), 1e-12); math.Abs(r-1) > vmcPartSizeFrac {
			scaled = true
		}
	}
	geoSame := exp.Geo != "" && exp.Geo == after.Geo
	boxes := vmcCmpHasBox(exp) && vmcCmpHasBox(after)

	// Moved.
	moveTol := vmcMoveTol(scale, exp, after)
	var mv [3]float64
	slack := 0.0
	switch {
	case !boxes:
		mv = vmcCmpSub(after.Loc, exp.Loc)
	case !turned && !scaled && !mirrored && exact:
		// The box moved as a whole, or grew from one side (a boom made longer at its tip didn't move).
		for i := 0; i < 3; i++ {
			mv[i] = vmcCmpSideShift(after.Box[0][i]-exp.Box[0][i], after.Box[1][i]-exp.Box[1][i], moveTol)
		}
	case geoSame:
		mv = vmcCmpSub(after.Loc, exp.Loc) // the same shape: where its origin went is where it went
	default:
		// The box's middle, less what turning, scaling or mirroring it about its origin did to the middle.
		le, ok1 := vmcCmpLinearOf(exp, qe)
		la, ok2 := vmcCmpLinearOf(after, qa)
		a := vmcCmpIdentity3()
		if inv, ok := vmcCmpInverse3(le); ok && ok1 && ok2 {
			a = vmcCmpMul3(la, inv)
		}
		me, ma := vmcCmpBoxMid(exp), vmcCmpBoxMid(after)
		off := vmcCmpSub(me, exp.Loc)
		mv = vmcCmpSub(vmcCmpSub(ma, me), vmcCmpSub(vmcCmpMulVec3(a, off), off))
		if !vmcCmpAxisAligned(a) || !exact {
			slack = vmcCmpPartOddSlack * vmcCmpLen(vmcCmpSub(after.Box[1], after.Box[0]))
		}
	}
	if d := vmcCmpLen(mv); d > moveTol+slack {
		add("moved", vmcCmpMoveWords(mv, moveTol), d)
	}

	// Turned.
	if turned {
		words := "turned " + vmcCmpDegrees(turn)
		if a := vmcCmpNamedAxis(vmcCmpTurnVec(qe, qa)); a != "" {
			words += " about " + a
		} else {
			words += " (about a tilted axis)"
		}
		add("turned", words, turn)
	}

	// Resized: by its own sizes when the facts give them (a tilted boom made shorter is shorter along its own
	// length, whatever its box does), else by its box's.
	own := ""
	if ownDims && vmcAngleBetween([4]float64{1, 0, 0, 0}, qa) > vmcPartTurnMin {
		own = "own " // its own X isn't the world's
	}
	switch {
	case ownDims:
		if words, amount := vmcCmpSizeWords(exp.Dims, after.Dims, own); words != "" {
			add("resized", words, amount)
		}
	case !boxes:
	case !turned && !mirrored && exact:
		if words, amount := vmcCmpSizeWords(vmcCmpBoxDims(exp), vmcCmpBoxDims(after), ""); words != "" {
			add("resized", words, amount)
		}
	case geoSame:
		if words, amount := vmcCmpOwnScaleWords(se, sa, vmcCmpBoxDims(after)); words != "" {
			add("resized", words, amount)
		}
	case exact:
		// A quarter turn (or a half) about X, Y or Z takes the box with it: its sides are the old ones swapped.
		if p, ok := vmcCmpQuarterTurn(vmcCmpQuatMul(qa, vmcCmpQuatConj(qe))); ok {
			d := vmcCmpBoxDims(exp)
			var turnedDims [3]float64
			for i := 0; i < 3; i++ {
				turnedDims[i] = d[p[i]]
			}
			if words, amount := vmcCmpSizeWords(turnedDims, vmcCmpBoxDims(after), ""); words != "" {
				add("resized", words, amount)
			}
		}
	}
	return out
}

// vmcCmpSideShift is how far a box moved along one axis, from how far its two sides did: when they moved the same
// way, the smaller of the two (the rest is a change of size); when one stayed or they went apart, nothing.
func vmcCmpSideShift(lo, hi, tol float64) float64 {
	switch {
	case math.Abs(lo) <= tol || math.Abs(hi) <= tol:
		return 0
	case lo > 0 && hi > 0:
		return math.Min(lo, hi)
	case lo < 0 && hi < 0:
		return math.Max(lo, hi)
	}
	return 0
}

// vmcCmpMoveWords is "moved 0.12 m along +X", with the second axis when it's over a third of the first.
func vmcCmpMoveWords(d [3]float64, tol float64) string {
	big := 0
	for i := 1; i < 3; i++ {
		if math.Abs(d[i]) > math.Abs(d[big]) {
			big = i
		}
	}
	words := "moved " + vmcCmpMetres(math.Abs(d[big])) + " m along " + vmcAxisWord(big, d[big])
	second, secondSize := -1, 0.0
	for i := 0; i < 3; i++ {
		if i != big && math.Abs(d[i]) > secondSize {
			second, secondSize = i, math.Abs(d[i])
		}
	}
	if second >= 0 && secondSize > math.Abs(d[big])/3 && secondSize > tol {
		words += " and " + vmcCmpMetres(secondSize) + " m along " + vmcAxisWord(second, d[second])
	}
	return words
}

func vmcAxisWord(i int, d float64) string {
	sign := "+"
	if d < 0 {
		sign = "-"
	}
	return sign + [3]string{"X", "Y", "Z"}[i]
}

// vmcCmpSizeWords says how a part's sizes changed: "X size 2.90 to 2.60 m" (own: "own X size", along its own
// axes), or "scaled 0.9 times" when all three changed by one factor. "" when none changed past the tolerance.
// amount is the biggest change in metres, or the factor.
func vmcCmpSizeWords(was, now [3]float64, own string) (string, float64) {
	var sizes []string
	changed := 0
	biggest := 0.0
	ratio := [3]float64{}
	for i := 0; i < 3; i++ {
		tol := math.Max(vmcPartSizeMin, vmcPartSizeFrac*math.Max(was[i], now[i]))
		if math.Abs(now[i]-was[i]) > tol {
			changed++
			a, b := vmcCmpMetresPair(was[i], now[i])
			sizes = append(sizes, fmt.Sprintf("%s%s size %s to %s m", own, [3]string{"X", "Y", "Z"}[i], a, b))
			biggest = math.Max(biggest, math.Abs(now[i]-was[i]))
		}
		if was[i] > 0 {
			ratio[i] = now[i] / was[i]
		}
	}
	if changed == 0 {
		return "", 0
	}
	if changed == 3 && ratio[0] > 0 && math.Abs(ratio[1]/ratio[0]-1) < 0.01 && math.Abs(ratio[2]/ratio[0]-1) < 0.01 {
		f := (ratio[0] + ratio[1] + ratio[2]) / 3
		return "scaled " + vmcCmpFactor(f) + " times", f
	}
	return strings.Join(sizes, ", "), biggest
}

// vmcCmpOwnScaleWords says how a part's own scale changed (its shape the same, so this is its change of size):
// "scaled 0.9 times", or "scaled 1.2 times along its own X". dims is its box now, which sets how much of a
// change is noise.
func vmcCmpOwnScaleWords(was, now, dims [3]float64) (string, float64) {
	size := math.Max(dims[0], math.Max(dims[1], dims[2]))
	var f [3]float64
	changed := 0
	far := 1.0
	for i := 0; i < 3; i++ {
		f[i] = math.Abs(now[i]) / math.Max(math.Abs(was[i]), 1e-12)
		if math.Abs(f[i]-1) > vmcPartSizeFrac && math.Abs(f[i]-1)*size > vmcPartSizeMin {
			changed++
		}
		if math.Abs(f[i]-1) > math.Abs(far-1) {
			far = f[i]
		}
	}
	if changed == 0 {
		return "", 0
	}
	if math.Abs(f[1]/f[0]-1) < 0.01 && math.Abs(f[2]/f[0]-1) < 0.01 {
		g := (f[0] + f[1] + f[2]) / 3
		return "scaled " + vmcCmpFactor(g) + " times", g
	}
	var parts []string
	for i := 0; i < 3; i++ {
		if math.Abs(f[i]-1) > vmcPartSizeFrac {
			parts = append(parts, vmcCmpFactor(f[i])+" times along its own "+[3]string{"X", "Y", "Z"}[i])
		}
	}
	return "scaled " + strings.Join(parts, " and "), far
}

// vmcCmpOwnDims says whether two states' Dims are a part's own sizes along its own axes (Blender's dimensions,
// which a turn leaves alone) rather than its box's: both give them, and one of them isn't its box's sizes. A
// part square to the world has the two the same, and its box says it as well.
func vmcCmpOwnDims(a, b VMCPart) bool {
	if a.Dims == ([3]float64{}) || b.Dims == ([3]float64{}) || !vmcCmpHasBox(a) || !vmcCmpHasBox(b) {
		return false
	}
	for _, p := range []VMCPart{a, b} {
		box := vmcCmpBoxDims(p)
		for i := 0; i < 3; i++ {
			if math.Abs(p.Dims[i]-box[i]) > math.Max(vmcPartSizeMin, vmcPartSizeFrac*math.Max(p.Dims[i], box[i])) {
				return true
			}
		}
	}
	return false
}

// vmcCmpShownOrHidden is a part shown or hidden from the render.
func vmcCmpShownOrHidden(before, after VMCPart) []VMCChange {
	switch {
	case before.Render && !after.Render:
		return []VMCChange{{Part: after.Name, Kind: "hidden", Words: "hidden"}}
	case !before.Render && after.Render:
		return []VMCChange{{Part: after.Name, Kind: "shown", Words: "shown again"}}
	}
	return nil
}

// vmcCmpLookChanges are a part's changes that aren't where it is: its shape, its paint, its modifiers. moved says
// a move, turn or change of size was found, which a script's new vertices explain by themselves.
func vmcCmpLookChanges(before, after VMCPart, moved bool) []VMCChange {
	var out []VMCChange
	add := func(kind, words string) {
		out = append(out, VMCChange{Part: after.Name, Kind: kind, Words: words})
	}
	counts := ""
	if before.Faces > 0 && after.Faces > 0 && before.Faces != after.Faces {
		counts = fmt.Sprintf(" (%s faces, was %s)", vmcCmpCount(after.Faces), vmcCmpCount(before.Faces))
	} else if before.Verts > 0 && after.Verts > 0 && before.Verts != after.Verts {
		counts = fmt.Sprintf(" (%s vertices, was %s)", vmcCmpCount(after.Verts), vmcCmpCount(before.Verts))
	}
	geoChanged := before.Geo != "" && after.Geo != "" && before.Geo != after.Geo
	switch {
	case (geoChanged || counts != "") && !moved:
		add("reshaped", "reshaped in place"+counts)
	case counts != "":
		add("reshaped", "reshaped"+counts)
	}
	matsBefore, matsAfter := strings.Join(before.Mats, ", "), strings.Join(after.Mats, ", ")
	switch {
	case matsBefore != matsAfter:
		add("repainted", "repainted: "+vmcCmpOr(matsBefore, "no material")+" to "+vmcCmpOr(matsAfter, "no material"))
	case before.MatHash != after.MatHash:
		add("repainted", "repainted (its materials' settings changed)")
	}
	switch {
	case before.ModHash == after.ModHash:
	case before.ModHash == "":
		add("modifiers", "modifiers added")
	case after.ModHash == "":
		add("modifiers", "modifiers removed")
	default:
		add("modifiers", "modifiers changed")
	}
	return out
}

func vmcCmpOr(s, instead string) string {
	if s == "" {
		return instead
	}
	return s
}

// ---------- a page's landmarks ----------

// vmcCmpPageChanges says what changed in one of a page's landmarks.
func vmcCmpPageChanges(before, after VMCPart) []VMCChange {
	out := vmcCmpShownOrHidden(before, after)
	out = append(out, vmcCmpPageMotion(before, after)...)
	return append(out, vmcCmpPageStyle(before, after)...)
}

// vmcCmpPageStyle is a landmark's own style and words changed: restyled (font, colour, background) and
// retexted. A background that changed only behind it, which it shows (vmcCmpStyleWords), isn't its own.
func vmcCmpPageStyle(before, after VMCPart) []VMCChange {
	var out []VMCChange
	if styled, _ := vmcCmpStyleWords(before, after, false); len(styled) > 0 {
		out = append(out, VMCChange{Part: after.Name, Kind: "restyled", Words: "restyled: " + strings.Join(styled, ", ")})
	}
	if before.TextHash != after.TextHash {
		words := "its text is now empty"
		if t := strings.TrimSpace(after.Text); t != "" {
			if len([]rune(t)) >= 60 {
				t += "…"
			}
			words = `text now "` + strings.ReplaceAll(t, `"`, "'") + `"`
		}
		out = append(out, VMCChange{Part: after.Name, Kind: "retexted", Words: words})
	}
	return out
}

// vmcCmpStyleWords says how a landmark's style changed, a piece each ("font … to …", "colour … to …",
// "background … to …"): its own, and what it only shows of a background that changed behind it. Its
// background (Bg, the backgrounds behind it laid over each other) and a see-through text colour over it (Color)
// are shown when its own (OwnBg, OwnColor) are known in both states and the same; with bgShown (the comparison
// found the landmark round it whose background it shows, vmcCmpBehind), its background is shown whatever they
// say. Not known in both (a state measured before they were kept), a change is its own, as it always was.
func vmcCmpStyleWords(before, after VMCPart, bgShown bool) (own, shown []string) {
	if before.Font != after.Font {
		own = append(own, "font "+vmcCmpOr(before.Font, "none")+" to "+vmcCmpOr(after.Font, "none"))
	}
	if before.Color != after.Color {
		w := "colour " + vmcCmpOr(before.Color, "none") + " to " + vmcCmpOr(after.Color, "none")
		if vmcCmpOwnSame(before.OwnColor, after.OwnColor) {
			shown = append(shown, w)
		} else {
			own = append(own, w)
		}
	}
	if before.Bg != after.Bg {
		w := "background " + vmcCmpOr(before.Bg, "none") + " to " + vmcCmpOr(after.Bg, "none")
		if bgShown || vmcCmpOwnSame(before.OwnBg, after.OwnBg) {
			shown = append(shown, w)
		} else {
			own = append(own, w)
		}
	}
	return own, shown
}

// vmcCmpOwnSame says a landmark's own colour (OwnBg, OwnColor) is known in both states and the same: a change of
// what shows is then a change behind it.
func vmcCmpOwnSame(a, b string) bool { return a != "" && a == b }

// vmcCmpPageMotion is how a landmark moved and was resized on the page, past 2 pixels: a side that stayed where it
// was makes a change of size, not a move.
func vmcCmpPageMotion(before, after VMCPart) []VMCChange {
	var out []VMCChange
	dx := vmcCmpSideShift(after.Box[0][0]-before.Box[0][0], after.Box[1][0]-before.Box[1][0], vmcPartPixMin)
	dy := vmcCmpSideShift(after.Box[0][1]-before.Box[0][1], after.Box[1][1]-before.Box[1][1], vmcPartPixMin)
	if d := math.Hypot(dx, dy); d > vmcPartPixMin {
		out = append(out, VMCChange{Part: after.Name, Kind: "moved", Words: "moved " + vmcPageWay(dx, dy), Amount: d})
	}
	wb, hb := before.Box[1][0]-before.Box[0][0], before.Box[1][1]-before.Box[0][1]
	wa, ha := after.Box[1][0]-after.Box[0][0], after.Box[1][1]-after.Box[0][1]
	if !vmcCmpHasBox(before) || !vmcCmpHasBox(after) {
		wb, hb, wa, ha = before.Dims[0], before.Dims[1], after.Dims[0], after.Dims[1]
	}
	var sizes []string
	if math.Abs(wa-wb) > vmcPartPixMin {
		sizes = append(sizes, fmt.Sprintf("width %s to %s px", vmcCmpPixels(wb), vmcCmpPixels(wa)))
	}
	if math.Abs(ha-hb) > vmcPartPixMin {
		sizes = append(sizes, fmt.Sprintf("height %s to %s px", vmcCmpPixels(hb), vmcCmpPixels(ha)))
	}
	if len(sizes) > 0 {
		out = append(out, VMCChange{Part: after.Name, Kind: "resized", Words: strings.Join(sizes, ", "), Amount: math.Max(math.Abs(wa-wb), math.Abs(ha-hb))})
	}
	return out
}

// vmcPageWay says how far and which way a page element moved: "40 px down", "40 px down and 12 px left".
func vmcPageWay(dx, dy float64) string {
	var ways []string
	if math.Abs(dy) > vmcPartPixMin {
		way := "down"
		if dy < 0 {
			way = "up"
		}
		ways = append(ways, vmcCmpPixels(math.Abs(dy))+" px "+way)
	}
	if math.Abs(dx) > vmcPartPixMin {
		way := "right"
		if dx < 0 {
			way = "left"
		}
		ways = append(ways, vmcCmpPixels(math.Abs(dx))+" px "+way)
	}
	return strings.Join(ways, " and ")
}

// ---------- how a parent's change carries its children ----------

// vmcCmpXform is the change of a part's place: x goes to loc1 + a(x - loc0). For a page, a move of move.
type vmcCmpXform struct {
	loc0, loc1 [3]float64
	a          vmcCmpMat3
	turn       [4]float64 // the turn in a, as a quaternion
	k          float64    // how much a scales, on average
	move       [2]float64 // pages: x and y
	page       bool
}

// vmcCmpPartXform is how a part's place changed between two states (what its children went along with).
func vmcCmpPartXform(before, after VMCPart, units string) (vmcCmpXform, bool) {
	if units == "px" {
		dx := vmcCmpSideShift(after.Box[0][0]-before.Box[0][0], after.Box[1][0]-before.Box[1][0], vmcPartPixMin)
		dy := vmcCmpSideShift(after.Box[0][1]-before.Box[0][1], after.Box[1][1]-before.Box[1][1], vmcPartPixMin)
		return vmcCmpXform{page: true, move: [2]float64{dx, dy}}, true
	}
	lb, ok1 := vmcCmpLinearOf(before, vmcCmpQuatUnit(before.Rot))
	la, ok2 := vmcCmpLinearOf(after, vmcCmpQuatUnit(after.Rot))
	inv, ok3 := vmcCmpInverse3(lb)
	if !ok1 || !ok2 || !ok3 {
		return vmcCmpXform{}, false
	}
	a := vmcCmpMul3(la, inv)
	return vmcCmpXform{
		loc0: before.Loc, loc1: after.Loc, a: a,
		turn: vmcCmpQuatMul(vmcCmpQuatUnit(after.Rot), vmcCmpQuatConj(vmcCmpQuatUnit(before.Rot))),
		k:    math.Cbrt(math.Abs(vmcCmpDet3(a))),
	}, true
}

func (t vmcCmpXform) apply(x [3]float64) [3]float64 {
	return vmcCmpAdd(t.loc1, vmcCmpMulVec3(t.a, vmcCmpSub(x, t.loc0)))
}

// vmcCmpCarry is where p would be had it only gone along with t. exact says its box is the box its geometry would
// really have (a box turned other than by quarter turns only holds it).
func vmcCmpCarry(p VMCPart, t vmcCmpXform) (VMCPart, bool) {
	out := p
	if t.page {
		for c := 0; c < 2; c++ {
			out.Box[0][c] += t.move[c]
			out.Box[1][c] += t.move[c]
			out.Loc[c] += t.move[c]
		}
		return out, true
	}
	out.Loc = t.apply(p.Loc)
	out.Rot = vmcCmpQuatMul(t.turn, vmcCmpQuatUnit(p.Rot))
	s := vmcCmpScaleOf(p)
	for i := range s {
		s[i] *= t.k
	}
	out.Scale = s
	if vmcCmpHasBox(p) {
		lo := [3]float64{math.Inf(1), math.Inf(1), math.Inf(1)}
		hi := [3]float64{math.Inf(-1), math.Inf(-1), math.Inf(-1)}
		for c := 0; c < 8; c++ {
			corner := [3]float64{p.Box[c&1][0], p.Box[c>>1&1][1], p.Box[c>>2&1][2]}
			q := t.apply(corner)
			for i := 0; i < 3; i++ {
				lo[i], hi[i] = math.Min(lo[i], q[i]), math.Max(hi[i], q[i])
			}
		}
		out.Box = [2][3]float64{lo, hi}
	}
	out.Dims = [3]float64{p.Dims[0] * t.k, p.Dims[1] * t.k, p.Dims[2] * t.k} // its own sizes, scaled with its parent
	return out, vmcCmpAxisAligned(t.a)
}

// ---------- small sums ----------

type vmcCmpMat3 [3][3]float64

func vmcCmpIdentity3() vmcCmpMat3 { return vmcCmpMat3{{1, 0, 0}, {0, 1, 0}, {0, 0, 1}} }

func vmcCmpMul3(a, b vmcCmpMat3) vmcCmpMat3 {
	var out vmcCmpMat3
	for i := 0; i < 3; i++ {
		for j := 0; j < 3; j++ {
			for k := 0; k < 3; k++ {
				out[i][j] += a[i][k] * b[k][j]
			}
		}
	}
	return out
}

func vmcCmpMulVec3(a vmcCmpMat3, v [3]float64) [3]float64 {
	var out [3]float64
	for i := 0; i < 3; i++ {
		out[i] = a[i][0]*v[0] + a[i][1]*v[1] + a[i][2]*v[2]
	}
	return out
}

func vmcCmpDet3(a vmcCmpMat3) float64 {
	return a[0][0]*(a[1][1]*a[2][2]-a[1][2]*a[2][1]) - a[0][1]*(a[1][0]*a[2][2]-a[1][2]*a[2][0]) + a[0][2]*(a[1][0]*a[2][1]-a[1][1]*a[2][0])
}

func vmcCmpInverse3(a vmcCmpMat3) (vmcCmpMat3, bool) {
	d := vmcCmpDet3(a)
	if math.Abs(d) < 1e-18 || math.IsNaN(d) {
		return vmcCmpMat3{}, false
	}
	var out vmcCmpMat3
	for i := 0; i < 3; i++ {
		for j := 0; j < 3; j++ {
			// cofactor of (j, i), for the adjugate
			r0, r1 := (j+1)%3, (j+2)%3
			c0, c1 := (i+1)%3, (i+2)%3
			out[i][j] = (a[r0][c0]*a[r1][c1] - a[r0][c1]*a[r1][c0]) / d
		}
	}
	return out, true
}

// vmcCmpAxisAligned says whether a takes boxes to boxes: each row and column has one entry that isn't (nearly) 0.
func vmcCmpAxisAligned(a vmcCmpMat3) bool {
	for i := 0; i < 3; i++ {
		row, col := 0, 0
		rmax, cmax := 0.0, 0.0
		for j := 0; j < 3; j++ {
			rmax, cmax = math.Max(rmax, math.Abs(a[i][j])), math.Max(cmax, math.Abs(a[j][i]))
		}
		for j := 0; j < 3; j++ {
			if math.Abs(a[i][j]) > 1e-3*rmax {
				row++
			}
			if math.Abs(a[j][i]) > 1e-3*cmax {
				col++
			}
		}
		if row != 1 || col != 1 {
			return false
		}
	}
	return true
}

// vmcCmpQuarterTurn says whether the turn q is a whole number of quarter turns about X, Y or Z, and if so which of
// a box's old sides each new side is (p[i]: the old axis that's now axis i).
func vmcCmpQuarterTurn(q [4]float64) ([3]int, bool) {
	m := vmcCmpQuatMat(q)
	var p [3]int
	for i := 0; i < 3; i++ {
		found := -1
		for j := 0; j < 3; j++ {
			if math.Abs(math.Abs(m[i][j])-1) < 0.01 {
				found = j
			}
		}
		if found < 0 {
			return p, false
		}
		p[i] = found
	}
	return p, p[0] != p[1] && p[1] != p[2] && p[0] != p[2]
}

func vmcCmpQuatUnit(q [4]float64) [4]float64 {
	n := vmcQuatLen(q)
	if n < 1e-12 || math.IsNaN(n) {
		return [4]float64{1, 0, 0, 0}
	}
	if q[0] < 0 { // q and -q are one orientation
		n = -n
	}
	return [4]float64{q[0] / n, q[1] / n, q[2] / n, q[3] / n}
}

func vmcCmpQuatConj(q [4]float64) [4]float64 { return [4]float64{q[0], -q[1], -q[2], -q[3]} }

func vmcCmpQuatMul(a, b [4]float64) [4]float64 {
	return [4]float64{
		a[0]*b[0] - a[1]*b[1] - a[2]*b[2] - a[3]*b[3],
		a[0]*b[1] + a[1]*b[0] + a[2]*b[3] - a[3]*b[2],
		a[0]*b[2] - a[1]*b[3] + a[2]*b[0] + a[3]*b[1],
		a[0]*b[3] + a[1]*b[2] - a[2]*b[1] + a[3]*b[0],
	}
}

// vmcCmpTurnVec is the axis of the turn from before to after, in the world (its length means nothing).
func vmcCmpTurnVec(before, after [4]float64) [3]float64 {
	r := vmcCmpQuatMul(after, vmcCmpQuatConj(before))
	return [3]float64{r[1], r[2], r[3]}
}

func vmcCmpQuatMat(q [4]float64) vmcCmpMat3 {
	q = vmcCmpQuatUnit(q)
	w, x, y, z := q[0], q[1], q[2], q[3]
	return vmcCmpMat3{
		{1 - 2*(y*y+z*z), 2 * (x*y - w*z), 2 * (x*z + w*y)},
		{2 * (x*y + w*z), 1 - 2*(x*x+z*z), 2 * (y*z - w*x)},
		{2 * (x*z - w*y), 2 * (y*z + w*x), 1 - 2*(x*x+y*y)},
	}
}

// vmcCmpLinearOf is a part's world matrix without its place: its turn q times its scale.
func vmcCmpLinearOf(p VMCPart, q [4]float64) (vmcCmpMat3, bool) {
	r := vmcCmpQuatMat(q)
	s := vmcCmpScaleOf(p)
	for i := 0; i < 3; i++ {
		for j := 0; j < 3; j++ {
			r[i][j] *= s[j]
		}
	}
	return r, s[0] != 0 && s[1] != 0 && s[2] != 0
}

// vmcCmpScaleOf is a part's scale, 1, 1, 1 when its facts didn't give one.
func vmcCmpScaleOf(p VMCPart) [3]float64 {
	if p.Scale == ([3]float64{}) {
		return [3]float64{1, 1, 1}
	}
	return p.Scale
}

func vmcCmpHasBox(p VMCPart) bool { return p.Box != ([2][3]float64{}) }

func vmcCmpBoxMid(p VMCPart) [3]float64 {
	if !vmcCmpHasBox(p) {
		return p.Loc
	}
	return [3]float64{(p.Box[0][0] + p.Box[1][0]) / 2, (p.Box[0][1] + p.Box[1][1]) / 2, (p.Box[0][2] + p.Box[1][2]) / 2}
}

// vmcCmpBoxDims is a part's sizes along X, Y and Z: its box's, or its Dims when it has no box.
func vmcCmpBoxDims(p VMCPart) [3]float64 {
	if !vmcCmpHasBox(p) {
		return p.Dims
	}
	return vmcCmpSub(p.Box[1], p.Box[0])
}

func vmcCmpSub(a, b [3]float64) [3]float64 { return [3]float64{a[0] - b[0], a[1] - b[1], a[2] - b[2]} }
func vmcCmpAdd(a, b [3]float64) [3]float64 { return [3]float64{a[0] + b[0], a[1] + b[1], a[2] + b[2]} }
func vmcCmpLen(v [3]float64) float64       { return math.Sqrt(v[0]*v[0] + v[1]*v[1] + v[2]*v[2]) }

// ---------- numbers in words ----------

// vmcCmpMetres is a length in metres with two decimals, or as many more as keep it within 5% of itself (four at
// most): 0.12, 2.60, 0.05, 0.015, 0.0011.
func vmcCmpMetres(v float64) string {
	for d := 2; ; d++ {
		s := strconv.FormatFloat(v, 'f', d, 64)
		shown, _ := strconv.ParseFloat(s, 64)
		if d == 4 || math.Abs(shown-v) <= 0.05*math.Abs(v) {
			return s
		}
	}
}

// vmcCmpMetresPair is two lengths with two decimals, or as many more as show the change between them within 10%
// (four at most): "2.90 to 2.60", "2.900 to 2.915".
func vmcCmpMetresPair(a, b float64) (string, string) {
	for d := 2; ; d++ {
		x, y := strconv.FormatFloat(a, 'f', d, 64), strconv.FormatFloat(b, 'f', d, 64)
		sx, _ := strconv.ParseFloat(x, 64)
		sy, _ := strconv.ParseFloat(y, 64)
		if d == 4 || math.Abs((sy-sx)-(b-a)) <= 0.1*math.Abs(b-a) {
			return x, y
		}
	}
}

// vmcCmpFactor is a factor as a person writes it: 0.9, 1.25, 1.333.
func vmcCmpFactor(f float64) string {
	s := strconv.FormatFloat(f, 'f', 2, 64)
	if s == "1.00" {
		s = strconv.FormatFloat(f, 'f', 3, 64)
	}
	s = strings.TrimRight(strings.TrimRight(s, "0"), ".")
	return s
}

// vmcCmpDegrees is an angle: "180°", "35°", "0.8°".
func vmcCmpDegrees(a float64) string {
	if a < 2 {
		return strconv.FormatFloat(a, 'f', 1, 64) + "°"
	}
	return strconv.FormatFloat(a, 'f', 0, 64) + "°"
}

// vmcCmpPixels is a number of page pixels, whole.
func vmcCmpPixels(v float64) string { return strconv.FormatFloat(math.Round(v), 'f', 0, 64) }

// vmcCmpCount is a count with thousands marked: 12,400.
func vmcCmpCount(n int) string {
	s := strconv.Itoa(n)
	if n < 0 {
		return "-" + vmcCmpCount(-n)
	}
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}
