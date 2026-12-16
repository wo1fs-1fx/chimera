package main

// What changed between two rounds of a visual memory (vmc.go's Snap calls these): the parts compared by their
// facts (vmc_part.go says what changed in one part), the views' clay pictures compared pixel by pixel and the
// regions that changed named by the parts under them, and each view's score against its target. Measured,
// so a model's "I fixed the bucket" can be checked against what it did.
//
// Tonight's perception study (tests/vmc/perception/REPORT.md) decided two things here: where something
// changed comes from the clay pass's difference (the ids pass alone misjudged it both ways: a part hidden
// behind its twin changed ids pixels but no clay ones, a mirrored part the other way round), and the ids pass
// only names what's there; and a part that leaves a fixed camera's frame is said in words.

import (
	"errors"
	"fmt"
	"image"
	"image/color"
	"math"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
)

const (
	vmcCmpPixLevels    = 12      // a pixel differs when a channel moved more than this (over mid grey)
	vmcCmpPixAlpha     = 64      // or its alpha clearly changed
	vmcCmpPixGrow      = 2       // a difference grown by this many pixels before it's joined into regions
	vmcCmpPixRegionMin = 0.00002 // a region under this share of the picture's pixels is noise...
	vmcCmpPixRegionLow = 6       // ...or under this many pixels
	vmcCmpPixOnlyMin   = 50      // pixels: a region no measured change explains is said in words from this size
	vmcCmpShadeReach   = 0.04    // ...unless a part with a measured change is this near (a share of the scene's size)
	vmcCmpRegionNames  = 8       // names a region keeps at most
	vmcCmpMidGrey      = 128
)

// vmcCmpChangeRed is the red the changes pictures outline regions in. vmcMarkupParts never takes it for a
// person's stroke, so a markup drawn over a changes picture doesn't ask about every part it boxed.
var vmcCmpChangeRed = color.NRGBA{R: 255, G: 36, B: 24, A: 255}

// vmcCompare compares round cur with prev, the round it's compared with: their parts, then their views'
// clay pictures (in prevViews and curViews, <view>.clay.png), each region that changed named by the ids pass
// of both rounds (Blender) or the landmarks' boxes (pages). It writes the current clay with each region
// outlined in red to changesDir/<view>.png. Its error says what couldn't be compared, in words; the changes
// and regions it gives are good either way.
func vmcCompare(prev, cur VMCFacts, prevViews, curViews string, rig VMCRig, changesDir string) ([]VMCChange, map[string][]VMCRegion, error) {
	units := cur.Units
	if units == "" {
		units = vmcUnits(rig.Kind)
	}
	scale := vmcCompareScale(prev, cur) // settling judges with the same (vmc_settle.go)
	var changes []VMCChange
	// Facts that couldn't be read come as nothing at all (not even an empty list of parts): then no part is new.
	if prev.Parts != nil || prev.Kind != "" {
		changes = vmcCmpCompareParts(prev, cur, scale, units)
		changes = append(changes, vmcCmpOutOfFrame(prev, cur, rig, changes)...)
	}

	var notes []string
	regions := map[string][]VMCRegion{}
	for _, view := range vmcCmpViewOrder(rig, cur) {
		rs, pixOnly, note := vmcCmpCompareView(view, prev, cur, prevViews, curViews, rig, changesDir, changes)
		if note != "" {
			notes = append(notes, note)
		}
		if len(rs) > 0 {
			regions[view] = rs
		}
		changes = append(changes, pixOnly...)
	}
	if len(regions) == 0 {
		regions = nil
	}
	if len(notes) > 0 {
		return changes, regions, errors.New(strings.Join(notes, " "))
	}
	return changes, regions, nil
}

// ---------- parts ----------

// vmcCmpCompareParts compares the parts by name: changed, added, removed, renamed (a part gone and a new one of
// the same shape), and children that only went along with their parent said once, as "moved with" it.
func vmcCmpCompareParts(prev, cur VMCFacts, scale float64, units string) []VMCChange {
	prevBy, curBy := map[string]VMCPart{}, map[string]VMCPart{}
	for _, p := range prev.Parts {
		if _, ok := prevBy[p.Name]; !ok && p.Name != "" {
			prevBy[p.Name] = p
		}
	}
	for _, p := range cur.Parts {
		if _, ok := curBy[p.Name]; !ok && p.Name != "" {
			curBy[p.Name] = p
		}
	}
	var gone, fresh []VMCPart
	for _, p := range prev.Parts {
		if _, ok := curBy[p.Name]; !ok && p.Name != "" {
			gone = append(gone, p)
		}
	}
	for _, p := range cur.Parts {
		if _, ok := prevBy[p.Name]; !ok && p.Name != "" {
			fresh = append(fresh, p)
		}
	}
	renamedFrom := vmcCmpRenames(gone, fresh, units) // new name to old
	wasName := func(name string) string {
		if old, ok := renamedFrom[name]; ok {
			return old
		}
		return name
	}
	parentOf := func(by map[string]VMCPart, p VMCPart) string {
		if p.Parent != "" || units != "px" {
			return p.Parent
		}
		return vmcCmpPageParent(p.Name, by)
	}
	prevAt, curAt := map[string]int{}, map[string]int{} // a landmark's place in its page's order
	for i, p := range prev.Parts {
		if _, ok := prevAt[p.Name]; !ok {
			prevAt[p.Name] = i
		}
	}
	for i, p := range cur.Parts {
		if _, ok := curAt[p.Name]; !ok {
			curAt[p.Name] = i
		}
	}
	renamedTo := map[string]bool{}
	for _, old := range renamedFrom {
		renamedTo[old] = true
	}
	// siblingShift: a page's landmark that moved because one beside it (in the landmark they're both in) came
	// in before it in the page's order, or went from before it: a card added at the front of a grid moves every
	// card after it to the next cell, one taken out moves them back a cell. It gives that one, and whether it
	// came (else it went).
	siblingShift := func(name string, before, after VMCPart) (string, bool, bool) {
		parent := parentOf(curBy, after)
		if wasName(parent) != parentOf(prevBy, before) {
			return "", false, false // it moved to another landmark: its own move
		}
		sib, at := "", -1
		for _, l := range fresh {
			if _, renamed := renamedFrom[l.Name]; renamed || l.Name == name || parentOf(curBy, l) != parent {
				continue
			}
			if i := curAt[l.Name]; i < curAt[name] && i > at {
				sib, at = l.Name, i
			}
		}
		if sib != "" {
			return sib, true, true
		}
		for _, l := range gone {
			if renamedTo[l.Name] || parentOf(prevBy, l) != parentOf(prevBy, before) {
				continue
			}
			if i := prevAt[l.Name]; i < prevAt[wasName(name)] && i > at {
				sib, at = l.Name, i
			}
		}
		return sib, false, sib != ""
	}

	// Each part's own changes, and whether it went along with its parent.
	type result struct {
		changes  []VMCChange
		followed string // the part whose move it went along with
		moved    bool   // it moved, turned, was resized or mirrored, by itself or with its parent
		done     bool
	}
	results := map[string]*result{}
	var resolve func(name string, depth int) *result
	resolve = func(name string, depth int) *result {
		if r := results[name]; r != nil && r.done {
			return r
		}
		r := &result{done: true}
		results[name] = r
		after := curBy[name]
		before, ok := prevBy[wasName(name)]
		if !ok {
			return r
		}
		world := vmcPartChanges(before, after, scale, units)
		r.moved = vmcCmpOwnMotion(world)
		r.changes = world
		parent := parentOf(curBy, after)
		pBefore, okB := prevBy[wasName(parent)]
		pAfter, okA := curBy[parent]
		var pr *result
		if parent != "" && okA && okB && wasName(parent) == parentOf(prevBy, before) && depth <= 64 {
			pr = resolve(parent, depth+1)
		}
		if pr == nil || !pr.moved || !r.moved || !vmcCarriedBy(pBefore, pAfter, scale, units) {
			// A page's landmark pushed down (or up) by one above it that grew, shrank, came or went, or by what's
			// above it inside the section it's in (a paragraph that isn't a landmark got longer).
			if units == "px" && r.moved {
				by, words, ok := vmcCmpPushedBy(name, before, after, prevBy, curBy, wasName, fresh, gone, renamedFrom)
				if !ok && pr != nil && okA && okB {
					by, words, ok = vmcCmpPushedWithin(before, after, pBefore, pAfter, parent)
				}
				if ok {
					r.followed = by
					r.changes = append([]VMCChange{{Part: name, Kind: "moved", Words: words, Amount: math.Abs(after.Box[0][1] - before.Box[0][1]), Followed: by}},
						vmcCmpPageLooks(before, after)...)
				} else if sib, came, ok := siblingShift(name, before, after); ok {
					// Its move and size went with the landmark that came or went (so a settled card isn't broken
					// by a card added before it); its colours, font and words are still its own.
					r.followed = sib
					r.changes = vmcCmpWithSibling(world, sib, came)
				}
			}
			// A part carried by the end of the part it hangs from, which grew or shrank there (an arm made longer
			// at its tip, its bucket with it), though the arm itself didn't move.
			if units != "px" && r.moved && pr != nil && okA && okB {
				if words, ok := vmcCmpGrewWith(before, after, pBefore, pAfter, pr.changes, parent, scale); ok {
					r.followed = parent
					var rest []VMCChange
					for _, c := range world {
						if c.Kind != "moved" {
							rest = append(rest, c)
						}
					}
					dist := vmcCmpLen(vmcCmpSub(vmcCmpBoxMid(after), vmcCmpBoxMid(before)))
					r.changes = append([]VMCChange{{Part: name, Kind: "moved", Words: words, Amount: dist, Followed: parent}}, rest...)
				}
			}
			return r
		}
		root := parent
		if pr.followed != "" && !vmcCmpOwnMotion(pr.changes) {
			root = pr.followed
		}
		own := vmcRelativeChanges(before, after, pBefore, pAfter, scale, units)
		dist := vmcCmpLen(vmcCmpSub(vmcCmpBoxMid(after), vmcCmpBoxMid(before)))
		r.followed = root
		r.changes = append([]VMCChange{{Part: name, Kind: "moved", Words: "moved with " + root, Amount: dist, Followed: root}}, own...)
		return r
	}

	// A page's landmark whose background changed only as the one it's in did shows that one's (vmcCmpBehind):
	// that change is said as following it, the way a section pushed down by the one above it is, and isn't its
	// own. Its own font, colour and words still are.
	shows := func(name string, cs []VMCChange) []VMCChange {
		before, ok := prevBy[wasName(name)]
		if units != "px" || !ok {
			return cs
		}
		after := curBy[name]
		q := vmcCmpBehind(before, after, prevBy, curBy, wasName, parentOf)
		if q == "" {
			return cs
		}
		own, shown := vmcCmpStyleWords(before, after, true)
		out := make([]VMCChange, 0, len(cs)+1)
		for _, c := range cs {
			if c.Kind == "restyled" && c.Followed == "" {
				if len(own) == 0 {
					continue
				}
				c.Words = "restyled: " + strings.Join(own, ", ")
			}
			out = append(out, c)
		}
		return append(out, VMCChange{Part: name, Kind: "restyled", Followed: q,
			Words: "restyled: " + strings.Join(shown, ", ") + " as " + q + "'s background changed"})
	}

	var out []VMCChange
	seen := map[string]bool{}
	for _, p := range cur.Parts {
		if p.Name == "" || seen[p.Name] {
			continue
		}
		seen[p.Name] = true
		if old, ok := renamedFrom[p.Name]; ok {
			out = append(out, VMCChange{Part: p.Name, Kind: "renamed", Words: "renamed from " + old})
			out = append(out, shows(p.Name, resolve(p.Name, 0).changes)...)
			continue
		}
		if _, ok := prevBy[p.Name]; !ok {
			out = append(out, VMCChange{Part: p.Name, Kind: "added", Words: vmcCmpAddedWords(p, units)})
			continue
		}
		out = append(out, shows(p.Name, resolve(p.Name, 0).changes)...)
	}
	renamed := map[string]bool{}
	for _, old := range renamedFrom {
		renamed[old] = true
	}
	for _, p := range gone {
		if !renamed[p.Name] {
			out = append(out, VMCChange{Part: p.Name, Kind: "removed", Words: "removed"})
		}
	}
	return out
}

// vmcCmpBehind is the landmark whose new background a page's landmark shows, when its background (Bg: the
// backgrounds behind it laid over each other) changed this round and its own didn't: the nearest landmark it's
// in whose own background changed. Its own (OwnBg) known in both rounds and the same says it didn't change its
// own. A round measured before own colours were kept goes by the backgrounds alone: the outermost landmark round
// it whose background changed exactly as its did, from the same colour to the same colour, is the one it shows
// (the hero made dark, its heading showing the same dark). "" when its own background changed, or no landmark
// round it explains it. parentOf gives a landmark's parent.
func vmcCmpBehind(before, after VMCPart, prevBy, curBy map[string]VMCPart, wasName func(string) string,
	parentOf func(map[string]VMCPart, VMCPart) string) string {
	if before.Bg == after.Bg || before.OwnBg != "" && after.OwnBg != "" && before.OwnBg != after.OwnBg {
		return ""
	}
	known := vmcCmpOwnSame(before.OwnBg, after.OwnBg)
	q := ""
	seen := map[string]bool{after.Name: true}
	for a := parentOf(curBy, after); a != "" && !seen[a]; a = parentOf(curBy, curBy[a]) {
		seen[a] = true
		aAfter := curBy[a]
		aBefore, ok := prevBy[wasName(a)]
		if !ok || aBefore.Bg == aAfter.Bg {
			break
		}
		if aBefore.OwnBg != "" && aAfter.OwnBg != "" {
			if aBefore.OwnBg != aAfter.OwnBg {
				return a // its own background changed: it's the one shown
			}
			continue // it only shows a change behind it too
		}
		if aBefore.Bg != before.Bg || aAfter.Bg != after.Bg {
			break
		}
		q = a
	}
	if known {
		return "" // no landmark round it changed its own: what changed is behind them all (the pictures say so)
	}
	return q
}

// vmcCmpPushedBy says whether a page's landmark only moved straight up or down because a landmark above it grew,
// shrank, was added or was removed (the page flowed round it), and if so which one, with the words for it.
func vmcCmpPushedBy(name string, before, after VMCPart, prevBy, curBy map[string]VMCPart, wasName func(string) string,
	fresh, gone []VMCPart, renamedFrom map[string]string) (string, string, bool) {
	top, bottom := func(p VMCPart) float64 { return p.Box[0][1] }, func(p VMCPart) float64 { return p.Box[1][1] }
	height := func(p VMCPart) float64 { return p.Box[1][1] - p.Box[0][1] }
	dy := top(after) - top(before)
	if math.Abs(dy) <= vmcPartPixMin || math.Abs(after.Box[0][0]-before.Box[0][0]) > vmcPartPixMin ||
		math.Abs(height(after)-height(before)) > vmcPartPixMin || math.Abs(vmcCmpBoxDims(after)[0]-vmcCmpBoxDims(before)[0]) > vmcPartPixMin {
		return "", "", false
	}
	related := func(a, b string) bool {
		return strings.HasPrefix(b, a+" ") || strings.HasPrefix(a, b+" ")
	}
	way := "down"
	if dy < 0 {
		way = "up"
	}
	amount := vmcCmpPixels(math.Abs(dy)) + " px " + way
	best, bestArea := "", math.Inf(1)
	for n, la := range curBy {
		lb, ok := prevBy[wasName(n)]
		if !ok || n == name || related(n, name) || bottom(lb) > top(before)+vmcPartPixMin {
			continue
		}
		if math.Abs(top(la)-top(lb)) <= vmcPartPixMin && math.Abs((bottom(la)-bottom(lb))-dy) <= vmcPartPixMin {
			if area := vmcCmpBoxDims(lb)[0] * height(lb); area < bestArea || area == bestArea && n < best {
				best, bestArea = n, area
			}
		}
	}
	if best != "" {
		grew := "grew"
		if dy < 0 {
			grew = "shrank"
		}
		return best, "moved " + amount + " as " + best + " " + grew, true
	}
	if dy > 0 {
		for _, l := range fresh {
			if _, renamed := renamedFrom[l.Name]; renamed || related(l.Name, name) {
				continue
			}
			if bottom(l) <= top(after)+vmcPartPixMin && height(l) <= dy+vmcPartPixMin && height(l) >= dy/2 {
				return l.Name, "moved " + amount + " below the new " + l.Name, true
			}
		}
	} else {
		renamed := map[string]bool{}
		for _, old := range renamedFrom {
			renamed[old] = true
		}
		for _, l := range gone {
			if renamed[l.Name] || related(l.Name, name) {
				continue
			}
			if bottom(l) <= top(before)+vmcPartPixMin && height(l) <= -dy+vmcPartPixMin && height(l) >= -dy/2 {
				return l.Name, "moved " + amount + " into the room " + l.Name + " left", true
			}
		}
	}
	return "", "", false
}

// vmcCmpWithSibling is a landmark's changes with its move and its change of size said to go with sib, a
// landmark beside it that came in before it (came) or went from before it: "moved 320 px right as X came in
// before it", "moved 320 px left into the place X left".
func vmcCmpWithSibling(changes []VMCChange, sib string, came bool) []VMCChange {
	out := make([]VMCChange, 0, len(changes))
	for _, c := range changes {
		switch {
		case c.Kind != "moved" && c.Kind != "resized":
		case came:
			c.Words += " as " + sib + " came in before it"
			c.Followed = sib
		case c.Kind == "moved":
			c.Words += " into the place " + sib + " left"
			c.Followed = sib
		default:
			c.Words += " as " + sib + " went from before it"
			c.Followed = sib
		}
		out = append(out, c)
	}
	return out
}

// vmcCmpPushedWithin says whether a page's landmark only moved straight up or down because what's above it
// inside the landmark it's in grew or shrank (words that aren't a landmark got longer, say): it kept its size,
// its side and its room to its container's bottom, which grew at the bottom by as much while its top stayed.
func vmcCmpPushedWithin(before, after, pBefore, pAfter VMCPart, parent string) (string, string, bool) {
	dy := after.Box[0][1] - before.Box[0][1]
	same := func(a, b float64) bool { return math.Abs(a-b) <= vmcPartPixMin }
	if math.Abs(dy) <= vmcPartPixMin || !same(after.Box[0][0], before.Box[0][0]) || !same(after.Box[1][0], before.Box[1][0]) ||
		!same(after.Box[1][1]-after.Box[0][1], before.Box[1][1]-before.Box[0][1]) ||
		!same(pAfter.Box[0][1], pBefore.Box[0][1]) || !same(pAfter.Box[1][1]-pBefore.Box[1][1], dy) {
		return "", "", false
	}
	way, grew := "down", "grew"
	if dy < 0 {
		way, grew = "up", "shrank"
	}
	return parent, "moved " + vmcCmpPixels(math.Abs(dy)) + " px " + way + " as " + parent + " " + grew, true
}

// vmcCmpGrewWith says whether a part moved only because the end of the part it hangs from moved with it: the
// parent changed its shape or size but not its place or turn (its mesh made longer at the tip), and the part
// moved as the side of the parent's box it's on did (to within a tolerance). Words: "moved 0.40 m along +X as
// Arm_Body grew".
func vmcCmpGrewWith(before, after, pBefore, pAfter VMCPart, parentChanges []VMCChange, parent string, scale float64) (string, bool) {
	reshaped := false
	for _, c := range parentChanges {
		switch c.Kind {
		case "moved", "turned", "mirrored":
			return "", false // its own move is carried as following (vmcCarriedBy), not this
		case "resized", "reshaped":
			reshaped = true
		}
	}
	if !reshaped || !vmcCmpHasBox(before) || !vmcCmpHasBox(after) || !vmcCmpHasBox(pBefore) || !vmcCmpHasBox(pAfter) ||
		vmcAngleBetween(before.Rot, after.Rot) > vmcPartTurnMin {
		return "", false
	}
	d := vmcCmpSub(vmcCmpBoxMid(after), vmcCmpBoxMid(before))
	mid, pmid := vmcCmpBoxMid(before), vmcCmpBoxMid(pBefore)
	var want [3]float64
	for i := 0; i < 3; i++ {
		lo, hi := pAfter.Box[0][i]-pBefore.Box[0][i], pAfter.Box[1][i]-pBefore.Box[1][i]
		switch {
		case mid[i] > pmid[i]:
			want[i] = hi
		case mid[i] < pmid[i]:
			want[i] = lo
		default:
			want[i] = (lo + hi) / 2
		}
	}
	tol := math.Max(3*vmcMoveTol(scale, before, after), 0.05*vmcCmpLen(want))
	if vmcCmpLen(want) <= tol || vmcCmpLen(vmcCmpSub(d, want)) > tol {
		return "", false
	}
	grew := "grew"
	if vmcCmpLen(vmcCmpBoxDims(pAfter)) < vmcCmpLen(vmcCmpBoxDims(pBefore)) {
		grew = "shrank"
	}
	return vmcCmpMoveWords(d, vmcMoveTol(scale, before, after)) + " as " + parent + " " + grew, true
}

// vmcCmpPageLooks are a landmark's changes that aren't where it is: its style, text and whether it shows.
func vmcCmpPageLooks(before, after VMCPart) []VMCChange {
	var out []VMCChange
	for _, c := range vmcCmpPageChanges(before, after) {
		if c.Kind != "moved" && c.Kind != "resized" {
			out = append(out, c)
		}
	}
	return out
}

// vmcCmpOwnMotion says whether changes include a move, a turn, a change of size or a mirroring of a part's own
// (not one it went along with).
func vmcCmpOwnMotion(changes []VMCChange) bool {
	for _, c := range changes {
		if c.Followed != "" {
			continue
		}
		switch c.Kind {
		case "moved", "turned", "resized", "mirrored":
			return true
		}
	}
	return false
}

// vmcCmpRenames pairs parts gone with new ones that are the same thing under a new name: the same shape (Geo),
// or the same faces and a box within 1% (Blender), or the same tag, text and size (a page's landmarks). The
// closest pairs first. It gives each new name's old one.
func vmcCmpRenames(gone, fresh []VMCPart, units string) map[string]string {
	type pair struct {
		old, new string
		strong   bool
		dist     float64
	}
	var pairs []pair
	for _, g := range gone {
		for _, n := range fresh {
			if g.Type != "" && n.Type != "" && g.Type != n.Type {
				continue
			}
			strong, same := false, false
			switch {
			case g.Geo != "" && g.Geo == n.Geo:
				strong, same = true, true
			case units == "px":
				same = (g.TextHash != "" && g.TextHash == n.TextHash || g.TextHash == "" && n.TextHash == "" && g.Text == n.Text) &&
					vmcCmpNear(vmcCmpBoxDims(g)[0], vmcCmpBoxDims(n)[0]) && vmcCmpNear(vmcCmpBoxDims(g)[1], vmcCmpBoxDims(n)[1])
			case g.Faces > 0 && g.Faces == n.Faces:
				size := math.Max(vmcCmpLen(vmcCmpBoxDims(g)), vmcCmpLen(vmcCmpBoxDims(n)))
				same = vmcCmpHasBox(g) && vmcCmpHasBox(n)
				for i := 0; i < 2 && same; i++ {
					for c := 0; c < 3; c++ {
						if math.Abs(g.Box[i][c]-n.Box[i][c]) > 0.01*math.Max(size, 1e-3) {
							same = false
						}
					}
				}
			}
			if same {
				pairs = append(pairs, pair{g.Name, n.Name, strong, vmcCmpLen(vmcCmpSub(vmcCmpBoxMid(g), vmcCmpBoxMid(n)))})
			}
		}
	}
	sort.SliceStable(pairs, func(i, j int) bool {
		if pairs[i].strong != pairs[j].strong {
			return pairs[i].strong
		}
		if pairs[i].dist != pairs[j].dist {
			return pairs[i].dist < pairs[j].dist
		}
		return pairs[i].old+"\x00"+pairs[i].new < pairs[j].old+"\x00"+pairs[j].new
	})
	out := map[string]string{}
	used := map[string]bool{}
	for _, p := range pairs {
		if used["o"+p.old] || used["n"+p.new] {
			continue
		}
		used["o"+p.old], used["n"+p.new] = true, true
		out[p.new] = p.old
	}
	return out
}

// vmcCmpNear says two page sizes are the same, within 1% or 2 pixels.
func vmcCmpNear(a, b float64) bool {
	return math.Abs(a-b) <= math.Max(vmcPartPixMin, 0.01*math.Max(a, b))
}

// vmcCmpPageParent is the nearest landmark a page landmark sits in, from its selector path ("main > section >
// h2" sits in "main > section" when that's a landmark too).
func vmcCmpPageParent(name string, by map[string]VMCPart) string {
	for s := name; ; {
		i := strings.LastIndex(s, " > ")
		j := strings.LastIndex(s, " ")
		if i < 0 && j < 0 {
			return ""
		}
		if i >= 0 && i+2 >= j {
			s = s[:i]
		} else {
			s = s[:j]
		}
		s = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(s), ">"))
		if _, ok := by[s]; ok && s != name {
			return s
		}
	}
}

// vmcCmpAddedWords says where a new part is and how big: "added at 1.20, 0.40, 0.90 m, 1.20 × 0.40 × 0.30 m".
func vmcCmpAddedWords(p VMCPart, units string) string {
	words := "added"
	switch {
	case units == "px":
		d := vmcCmpBoxDims(p)
		words += fmt.Sprintf(" at %s, %s px, %s × %s px", vmcCmpPixels(p.Box[0][0]), vmcCmpPixels(p.Box[0][1]), vmcCmpPixels(d[0]), vmcCmpPixels(d[1]))
	case vmcCmpHasBox(p):
		m, d := vmcCmpBoxMid(p), vmcCmpBoxDims(p)
		words += fmt.Sprintf(" at %s, %s, %s m, %s × %s × %s m", vmcCmpMetres(m[0]), vmcCmpMetres(m[1]), vmcCmpMetres(m[2]), vmcCmpMetres(d[0]), vmcCmpMetres(d[1]), vmcCmpMetres(d[2]))
	}
	if !p.Render {
		words += ", hidden"
	}
	return words
}

// ---------- out of the frame ----------

// vmcCmpOutOfFrame says which parts that changed are now partly or wholly out of a view's frame: the cameras stay
// where they are, so a part that grows or moves can leave the picture, and the picture alone wouldn't say so.
// A part that went along with another that left the frame too isn't said again. Pages: only a landmark that's
// now wider than a view or off its side (the fold is no news on a page).
func vmcCmpOutOfFrame(prev, cur VMCFacts, rig VMCRig, changes []VMCChange) []VMCChange {
	changed := map[string]string{} // part to whom it went along with ("" for itself)
	was := map[string]string{}     // a renamed part's name to its old one
	for _, c := range changes {
		if c.Kind == "renamed" {
			was[c.Part] = strings.TrimPrefix(c.Words, "renamed from ")
		}
		if c.Kind == "removed" || c.Kind == "hidden" {
			continue
		}
		if prevRoot, ok := changed[c.Part]; !ok || prevRoot != "" {
			changed[c.Part] = c.Followed
		}
	}
	prevBy := map[string]VMCPart{}
	for _, p := range prev.Parts {
		prevBy[p.Name] = p
	}
	// Parts that changed themselves first, then those that went along with another.
	var order []VMCPart
	for _, own := range []bool{true, false} {
		for _, p := range cur.Parts {
			if root, ok := changed[p.Name]; ok && (root == "") == own {
				order = append(order, p)
			}
		}
	}
	var out []VMCChange
	for _, view := range vmcCmpViewOrder(rig, cur) {
		vf := cur.Views[view]
		pf := prev.Views[view]
		v, _ := vmcCmpRigView(rig, view)
		said := map[string]bool{}
		for _, p := range order {
			root := changed[p.Name]
			if !p.Render {
				continue
			}
			old := p.Name
			if o, ok := was[p.Name]; ok {
				old = o
			}
			before, existed := prevBy[old]
			how := ""
			if cur.Units == "px" {
				box, ok := vf.Boxes[p.Name]
				if !ok || v.Width <= 0 {
					continue
				}
				if vmcCmpPageSidesOut(box, v.Width) && (!existed || !vmcCmpPageSidesOut(pf.Boxes[old], v.Width)) {
					how = "partly out"
				}
			} else {
				wasOut := slices.Contains(pf.Out, old)
				switch {
				case slices.Contains(vf.Out, p.Name):
					if !existed || !wasOut {
						how = "out"
					}
				case vf.Pixels[p.Name] > 0 && vmcCmpBoxPastFrame(p, v) == 1:
					fewer := !existed || vf.Pixels[p.Name] < pf.Pixels[old]
					if fewer && (!existed || wasOut || vmcCmpBoxPastFrame(before, v) == 0) {
						how = "partly out"
					}
				}
			}
			if how == "" || root != "" && said[root] {
				continue
			}
			said[p.Name] = true
			now := "now "
			if !existed {
				now = ""
			}
			out = append(out, VMCChange{Part: p.Name, Kind: "out", Words: "is " + now + how + " of the " + view + " view", Followed: root})
		}
	}
	return out
}

func vmcCmpPageSidesOut(box [4]int, width int) bool {
	return box[2] > 0 && (box[0] < 0 || box[0]+box[2] > width)
}

// vmcCmpBoxPastFrame says where a part's box is against a camera's frame: 0 inside it, 1 partly past it, 2 wholly
// past it, -1 when the view's camera isn't known.
func vmcCmpBoxPastFrame(p VMCPart, v VMCView) int {
	if len(v.Matrix) != 16 || v.Width <= 0 || v.Height <= 0 || !vmcCmpHasBox(p) {
		return -1
	}
	var m vmcCmpMat3
	var t [3]float64
	for i := 0; i < 3; i++ {
		for j := 0; j < 3; j++ {
			m[i][j] = v.Matrix[i*4+j]
		}
		t[i] = v.Matrix[i*4+3]
	}
	inv, ok := vmcCmpInverse3(m)
	if !ok {
		return -1
	}
	ortho := v.Kind == "ortho" || v.Ortho > 0 && v.Lens == 0
	if !ortho && v.Lens <= 0 {
		return -1
	}
	sensor := v.Sensor
	if sensor <= 0 {
		sensor = 36
	}
	// Blender fits the sensor (or the orthographic size) to the frame's longer side, and a lens shift moves
	// the frame by that much of the longer side (a camera matched to a photo has one).
	long := float64(max(v.Width, v.Height))
	fw, fh := float64(v.Width)/long, float64(v.Height)/long
	var sx, sy float64
	if len(v.Shift) == 2 {
		sx, sy = v.Shift[0], v.Shift[1]
	}
	inside := 0
	for c := 0; c < 8; c++ {
		corner := [3]float64{p.Box[c&1][0], p.Box[c>>1&1][1], p.Box[c>>2&1][2]}
		q := vmcCmpMulVec3(inv, vmcCmpSub(corner, t)) // in the camera's space: it looks down -Z
		var half float64                              // half the frame's longer side, where the corner is
		if ortho {
			half = v.Ortho / 2
		} else {
			d := -q[2]
			if d <= 1e-6 {
				continue
			}
			half = d * sensor / 2 / v.Lens
		}
		hw, hh := half*fw, half*fh
		x, y := q[0]-sx*2*half, q[1]-sy*2*half
		if math.Abs(x) <= hw*1.001 && math.Abs(y) <= hh*1.001 {
			inside++
		}
	}
	switch inside {
	case 8:
		return 0
	case 0:
		return 2
	}
	return 1
}

func vmcCmpRigView(rig VMCRig, name string) (VMCView, bool) {
	for _, v := range rig.Views {
		if v.Name == name {
			return v, true
		}
	}
	return VMCView{Name: name}, false
}

// vmcCmpViewOrder is the views to compare: the rig's, in its order, then any other the facts have.
func vmcCmpViewOrder(rig VMCRig, cur VMCFacts) []string {
	var out []string
	for _, v := range rig.Views {
		out = vmcAddName(out, v.Name)
	}
	var more []string
	for v := range cur.Views {
		if !slices.Contains(out, v) && vmcPlainNameRe.MatchString(v) { // a view's name is a file's: only plain ones
			more = append(more, v)
		}
	}
	sort.Strings(more)
	return append(out, more...)
}

// ---------- pixels ----------

// vmcCmpCompareView compares one view's clay pictures: the regions that changed, each named, the changes picture
// written, and a change for each part a region shows changed that no measured change explains (what the
// numbers missed). note says what couldn't be compared.
func vmcCmpCompareView(view string, prev, cur VMCFacts, prevViews, curViews string, rig VMCRig, changesDir string, changes []VMCChange) ([]VMCRegion, []VMCChange, string) {
	curPath := filepath.Join(curViews, vmcFileName(view)+".clay.png")
	prevPath := filepath.Join(prevViews, vmcFileName(view)+".clay.png")
	if !fileExists(curPath) {
		return nil, nil, ""
	}
	if prevViews == "" || !fileExists(prevPath) {
		if prevViews != "" && fileExists(prevViews) && len(prev.Views) > 0 {
			return nil, nil, fmt.Sprintf("The %s view has no picture in the round before to compare with.", view)
		}
		return nil, nil, ""
	}
	a, err := vmcReadPNG(prevPath)
	if err != nil {
		return nil, nil, fmt.Sprintf("The %s view's picture in the round before couldn't be read (%v).", view, err)
	}
	b, err := vmcReadPNG(curPath)
	if err != nil {
		return nil, nil, fmt.Sprintf("The %s view's picture couldn't be read (%v).", view, err)
	}
	if a.Rect.Size() != b.Rect.Size() {
		return nil, nil, fmt.Sprintf("The %s view is %d × %d pixels now and was %d × %d, so its pixels weren't compared.",
			view, b.Rect.Dx(), b.Rect.Dy(), a.Rect.Dx(), a.Rect.Dy())
	}
	w, h := b.Rect.Dx(), b.Rect.Dy()
	diff := vmcCmpPixelDiff(a, b)
	grown := vmcCmpGrow(diff, w, h, vmcCmpPixGrow)
	regions, rm := vmcCmpRegions(diff, grown, w, h)

	changed := map[string]bool{}
	for _, c := range changes {
		changed[c.Part] = true
		if c.Kind == "renamed" {
			changed[strings.TrimPrefix(c.Words, "renamed from ")] = true
		}
	}
	var name func(r vmcCmpRawRegion) []string
	switch {
	case cur.Units == "px" || len(cur.Views[view].Boxes) > 0:
		name = func(r vmcCmpRawRegion) []string {
			return vmcCmpRegionLandmarks(r, prev.Views[view].Boxes, cur.Views[view].Boxes)
		}
	case len(regions) > 0: // the ids passes are read only when there's something to name
		before := vmcCmpIDsPicture(filepath.Join(prevViews, view+".ids.png"), prev.Views[view].IDs, w, h)
		after := vmcCmpIDsPicture(filepath.Join(curViews, view+".ids.png"), cur.Views[view].IDs, w, h)
		if before != nil || after != nil {
			name = func(r vmcCmpRawRegion) []string { return vmcCmpRegionParts(r, rm, diff, w, before, after, changed) }
		}
	}

	var out []VMCRegion
	only := map[string]int{} // part to the pixels of regions no measured change explains
	var order []string
	for _, r := range regions {
		reg := VMCRegion{Box: [4]int{r.x0, r.y0, r.x1 - r.x0 + 1, r.y1 - r.y0 + 1}, Pixels: r.pixels, Parts: []string{}}
		if name != nil {
			reg.Parts = name(r)
		}
		out = append(out, reg)
		if len(reg.Parts) > 0 && !slices.ContainsFunc(reg.Parts, func(p string) bool { return changed[p] }) {
			if _, ok := only[reg.Parts[0]]; !ok {
				order = append(order, reg.Parts[0])
			}
			only[reg.Parts[0]] += r.pixels
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Pixels > out[j].Pixels })

	if changesDir != "" {
		if err := vmcWritePNG(filepath.Join(changesDir, vmcFileName(view)+".png"), vmcCmpChangesPicture(b, out)); err != nil {
			return out, nil, fmt.Sprintf("The %s view's changes picture couldn't be written (%v).", view, err)
		}
	}
	var pixOnly []VMCChange
	for _, part := range order {
		if cur.Units == "m" && vmcCmpNearAChange(part, prev, cur, changes) {
			continue // a neighbour's change shaded it: the clay's soft light from the sky is shaded by what's beside a part
		}
		if n := only[part]; n >= vmcCmpPixOnlyMin {
			pixOnly = append(pixOnly, VMCChange{Part: part, Kind: "changed", Amount: float64(n),
				Words: fmt.Sprintf("looks different in the %s view (%s pixels), though none of its measured facts changed", view, vmcCmpCount(n))})
		}
	}
	return out, pixOnly, ""
}

// vmcCmpNearAChange says whether a part touches, or nearly touches (its box in either round within
// vmcCmpShadeReach of the scene's size), a part with a measured change this round. The clay is lit partly by
// a soft light from the whole sky, which what's beside a part shades, so a neighbour that moved or grew
// changes a part's pixels though the part didn't change (the frame's face under a hood made longer): that's
// the neighbour's change, not one the numbers missed.
func vmcCmpNearAChange(part string, prev, cur VMCFacts, changes []VMCChange) bool {
	reach := vmcCmpShadeReach * vmcCompareScale(prev, cur)
	boxes := func(name string) [][2][3]float64 {
		var out [][2][3]float64
		for _, f := range []VMCFacts{prev, cur} {
			for _, p := range f.Parts {
				if p.Name == name && p.Box[1][0] >= p.Box[0][0] && (p.Box != [2][3]float64{}) {
					out = append(out, p.Box)
				}
			}
		}
		return out
	}
	mine := boxes(part)
	for _, c := range changes {
		if c.Part == part || c.Kind == "changed" || c.Kind == "out" {
			continue
		}
		for _, a := range boxes(c.Part) {
			for _, b := range mine {
				if vmcCmpBoxGap(a, b) <= reach {
					return true
				}
			}
		}
	}
	return false
}

// vmcCmpBoxGap is how far apart two boxes are (0 when they touch or overlap).
func vmcCmpBoxGap(a, b [2][3]float64) float64 {
	sum := 0.0
	for i := 0; i < 3; i++ {
		d := math.Max(0, math.Max(a[0][i]-b[1][i], b[0][i]-a[1][i]))
		sum += d * d
	}
	return math.Sqrt(sum)
}

// vmcCmpPixelDiff marks the pixels that differ between two clay pictures of one size, both laid over mid grey: a
// channel more than vmcCmpPixLevels apart, or the alpha clearly changed.
func vmcCmpPixelDiff(a, b *image.NRGBA) []bool {
	n := len(a.Pix) / 4
	out := make([]bool, n)
	for i := 0; i < n; i++ {
		pa, pb := a.Pix[i*4:i*4+4], b.Pix[i*4:i*4+4]
		if vmcCmpAbsInt(int(pa[3])-int(pb[3])) > vmcCmpPixAlpha {
			out[i] = true
			continue
		}
		for c := 0; c < 3; c++ {
			if vmcCmpAbsInt(vmcCmpOverGrey(pa[c], pa[3])-vmcCmpOverGrey(pb[c], pb[3])) > vmcCmpPixLevels {
				out[i] = true
				break
			}
		}
	}
	return out
}

func vmcCmpOverGrey(v, a uint8) int {
	return (int(v)*int(a) + vmcCmpMidGrey*(255-int(a)) + 127) / 255
}

func vmcCmpAbsInt(x int) int {
	if x < 0 {
		return -x
	}
	return x
}

// vmcCmpGrow grows a mask by r pixels in every direction (a square), in two passes.
func vmcCmpGrow(mask []bool, w, h, r int) []bool {
	if r <= 0 {
		return slices.Clone(mask)
	}
	rows := make([]bool, len(mask))
	for y := 0; y < h; y++ {
		last := -1 << 30 // the last marked x
		for x := 0; x < w+r; x++ {
			if x < w && mask[y*w+x] {
				last = x
			}
			if t := x - r; t >= 0 && t < w && x-last <= 2*r {
				rows[y*w+t] = true
			}
		}
	}
	out := make([]bool, len(mask))
	for x := 0; x < w; x++ {
		last := -1 << 30
		for y := 0; y < h+r; y++ {
			if y < h && rows[y*w+x] {
				last = y
			}
			if t := y - r; t >= 0 && t < h && y-last <= 2*r {
				out[t*w+x] = true
			}
		}
	}
	return out
}

// vmcCmpRawRegion is a region as found: its box (inclusive), how many of its pixels really differ, and its id
// in its view's vmcCmpRegionMap.
type vmcCmpRawRegion struct {
	x0, y0, x1, y1 int
	pixels         int // pixels that differ
	id             int32
}

// vmcCmpRegionMap says which region each pixel of a view belongs to: its grown component (labels, 0 for none),
// and the region that component became part of (owner).
type vmcCmpRegionMap struct {
	labels []int32
	owner  []int32
}

// in says whether pixel i is part of region r.
func (m vmcCmpRegionMap) in(i int, r vmcCmpRawRegion) bool {
	l := m.labels[i]
	return l != 0 && m.owner[l] == r.id
}

// vmcCmpRegions joins the grown difference into regions (4-connected), each with how many of its pixels really
// differ; those too small to matter are dropped, and one whose box lies inside another's joins it.
func vmcCmpRegions(diff, grown []bool, w, h int) ([]vmcCmpRawRegion, vmcCmpRegionMap) {
	minPix := max(vmcCmpPixRegionLow, int(math.Ceil(vmcCmpPixRegionMin*float64(w*h))))
	m := vmcCmpRegionMap{labels: make([]int32, len(grown)), owner: []int32{0}}
	var out []vmcCmpRawRegion
	var stack []int32
	for start, g := range grown {
		if !g || m.labels[start] != 0 {
			continue
		}
		id := int32(len(m.owner))
		m.owner = append(m.owner, id)
		r := vmcCmpRawRegion{x0: w, y0: h, x1: -1, y1: -1, id: id}
		m.labels[start] = id
		stack = append(stack[:0], int32(start))
		for len(stack) > 0 {
			i := int(stack[len(stack)-1])
			stack = stack[:len(stack)-1]
			x, y := i%w, i/w
			r.x0, r.y0, r.x1, r.y1 = min(r.x0, x), min(r.y0, y), max(r.x1, x), max(r.y1, y)
			if diff[i] {
				r.pixels++
			}
			for _, j := range [4]int{i - 1, i + 1, i - w, i + w} {
				if j < 0 || j >= len(grown) || (j == i-1 && x == 0) || (j == i+1 && x == w-1) {
					continue
				}
				if grown[j] && m.labels[j] == 0 {
					m.labels[j] = id
					stack = append(stack, int32(j))
				}
			}
		}
		if r.pixels >= minPix {
			out = append(out, r)
		}
	}
	// A region whose box lies inside another's is part of that one's change (a cab's window pillar inside the
	// moved cab's box): one box, not boxes in a box.
	sort.SliceStable(out, func(i, j int) bool {
		return (out[i].x1-out[i].x0+1)*(out[i].y1-out[i].y0+1) > (out[j].x1-out[j].x0+1)*(out[j].y1-out[j].y0+1)
	})
	kept := out[:0]
	for _, r := range out {
		inside := false
		for k := range kept {
			if b := &kept[k]; r.x0 >= b.x0 && r.y0 >= b.y0 && r.x1 <= b.x1 && r.y1 <= b.y1 {
				b.pixels += r.pixels
				m.owner[r.id] = b.id
				inside = true
				break
			}
		}
		if !inside {
			kept = append(kept, r)
		}
	}
	return kept, m
}

// vmcCmpIDs is an ids pass read: each pixel's part as an index into names, from 1 (0: no part).
type vmcCmpIDs struct {
	at    []uint16
	names []string
}

// name is pixel i's part ("" for none).
func (p *vmcCmpIDs) name(i int) string {
	if p == nil || p.at[i] == 0 {
		return ""
	}
	return p.names[p.at[i]-1]
}

// vmcCmpIDsPicture reads a view's ids pass, decoding each colour to the nearest part colour within 3 a channel
// (ids: part to "#rrggbb"). nil when there's no such picture of size w × h.
func vmcCmpIDsPicture(p string, ids map[string]string, w, h int) *vmcCmpIDs {
	if len(ids) == 0 || !fileExists(p) {
		return nil
	}
	img, err := vmcReadPNG(p)
	if err != nil || img.Rect.Dx() != w || img.Rect.Dy() != h {
		return nil
	}
	return vmcCmpDecodeIDs(img, ids)
}

// vmcCmpDecodeIDs is an ids pass's pixels as parts.
func vmcCmpDecodeIDs(img *image.NRGBA, ids map[string]string) *vmcCmpIDs {
	dec := vmcCmpNewIDDecoder(ids)
	out := &vmcCmpIDs{at: make([]uint16, len(img.Pix)/4), names: dec.names}
	for i := range out.at {
		px := img.Pix[i*4 : i*4+3]
		out.at[i] = dec.part(px[0], px[1], px[2])
	}
	return out
}

// vmcCmpIDDecoder turns an ids-pass colour into its part: the nearest part colour within 3 a channel, so an
// off-by-one never misnames. Black (the background) and anything further are no part.
type vmcCmpIDDecoder struct {
	cols  [][3]int
	names []string
	seen  map[[3]uint8]uint16
}

func vmcCmpNewIDDecoder(ids map[string]string) *vmcCmpIDDecoder {
	d := &vmcCmpIDDecoder{seen: map[[3]uint8]uint16{}}
	names := make([]string, 0, len(ids))
	for n := range ids {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		if c, ok := vmcCmpHexColour(ids[n]); ok && len(d.names) < 65535 {
			d.cols = append(d.cols, c)
			d.names = append(d.names, n)
		}
	}
	return d
}

// part is a colour's part, as its index in d.names from 1 (0: none).
func (d *vmcCmpIDDecoder) part(r, g, b uint8) uint16 {
	key := [3]uint8{r, g, b}
	if p, ok := d.seen[key]; ok {
		return p
	}
	best, bestD := uint16(0), 4
	for i, c := range d.cols {
		dd := max(vmcCmpAbsInt(int(r)-c[0]), vmcCmpAbsInt(int(g)-c[1]), vmcCmpAbsInt(int(b)-c[2]))
		if dd < bestD {
			best, bestD = uint16(i+1), dd
		}
	}
	d.seen[key] = best
	return best
}

func vmcCmpHexColour(s string) ([3]int, bool) {
	s = strings.TrimPrefix(strings.TrimSpace(s), "#")
	if len(s) != 6 {
		return [3]int{}, false
	}
	v, err := strconv.ParseUint(s, 16, 32)
	if err != nil {
		return [3]int{}, false
	}
	return [3]int{int(v >> 16), int(v >> 8 & 0xff), int(v & 0xff)}, true
}

// vmcCmpRegionParts names a region from the ids pass of both rounds: the parts on its changed pixels before or
// after, those with a measured change first, then the others that hold a fair share of it, each most first.
func vmcCmpRegionParts(r vmcCmpRawRegion, rm vmcCmpRegionMap, diff []bool, w int, before, after *vmcCmpIDs, changed map[string]bool) []string {
	count := map[string]int{}
	total := 0
	for y := r.y0; y <= r.y1; y++ {
		for x := r.x0; x <= r.x1; x++ {
			i := y*w + x
			if !diff[i] || !rm.in(i, r) {
				continue
			}
			was, now := before.name(i), after.name(i)
			if was != "" || now != "" {
				total++
			}
			if was != "" {
				count[was]++
			}
			if now != "" && now != was {
				count[now]++
			}
		}
	}
	anyChanged := false
	for p := range count {
		if changed[p] {
			anyChanged = true
		}
	}
	type pc struct {
		name    string
		n       int
		changed bool
	}
	var list []pc
	for p, n := range count {
		switch {
		case changed[p]:
		case anyChanged && (n < 3 || n*10 < total):
			continue // a part a change only uncovered, beside the one that changed
		case n < 3 || n*20 < total:
			continue
		}
		list = append(list, pc{p, n, changed[p]})
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].changed != list[j].changed {
			return list[i].changed
		}
		if list[i].n != list[j].n {
			return list[i].n > list[j].n
		}
		return list[i].name < list[j].name
	})
	out := []string{}
	for _, p := range list {
		if len(out) == vmcCmpRegionNames {
			break
		}
		out = append(out, p.name)
	}
	return out
}

// vmcCmpRegionLandmarks names a region of a page from its landmarks' boxes in that view (either round): the
// smallest box holding the region's middle first, then the ones it overlaps most.
func vmcCmpRegionLandmarks(r vmcCmpRawRegion, before, after map[string][4]int) []string {
	cx, cy := float64(r.x0+r.x1+1)/2, float64(r.y0+r.y1+1)/2
	type cand struct {
		name    string
		holds   bool
		area    int
		overlap int
	}
	byName := map[string]*cand{}
	for _, boxes := range []map[string][4]int{after, before} {
		for name, b := range boxes {
			if b[2] <= 0 || b[3] <= 0 {
				continue
			}
			c := byName[name]
			if c == nil {
				c = &cand{name: name, area: b[2] * b[3]}
				byName[name] = c
			}
			if cx >= float64(b[0]) && cx < float64(b[0]+b[2]) && cy >= float64(b[1]) && cy < float64(b[1]+b[3]) {
				if !c.holds || b[2]*b[3] < c.area {
					c.area = b[2] * b[3]
				}
				c.holds = true
			}
			ox := min(r.x1+1, b[0]+b[2]) - max(r.x0, b[0])
			oy := min(r.y1+1, b[1]+b[3]) - max(r.y0, b[1])
			if ox > 0 && oy > 0 && ox*oy > c.overlap {
				c.overlap = ox * oy
			}
		}
	}
	var first *cand
	for _, c := range byName {
		if c.holds && (first == nil || c.area < first.area || c.area == first.area && c.name < first.name) {
			first = c
		}
	}
	var rest []*cand
	for _, c := range byName {
		if c != first && c.overlap > 0 {
			rest = append(rest, c)
		}
	}
	sort.Slice(rest, func(i, j int) bool {
		if rest[i].overlap != rest[j].overlap {
			return rest[i].overlap > rest[j].overlap
		}
		return rest[i].name < rest[j].name
	})
	out := []string{}
	if first != nil {
		out = append(out, first.name)
	}
	for _, c := range rest {
		if len(out) == vmcCmpRegionNames {
			break
		}
		out = append(out, c.name)
	}
	return out
}

// vmcCmpChangesPicture is the current clay laid over mid grey, each region outlined in red, 2 pixels.
func vmcCmpChangesPicture(clay *image.NRGBA, regions []VMCRegion) *image.NRGBA {
	out := image.NewNRGBA(clay.Rect)
	for i := 0; i+3 < len(clay.Pix); i += 4 {
		a := clay.Pix[i+3]
		for c := 0; c < 3; c++ {
			out.Pix[i+c] = uint8(vmcCmpOverGrey(clay.Pix[i+c], a))
		}
		out.Pix[i+3] = 255
	}
	w, h := out.Rect.Dx(), out.Rect.Dy()
	for _, r := range regions {
		x0, y0, x1, y1 := r.Box[0], r.Box[1], r.Box[0]+r.Box[2]-1, r.Box[1]+r.Box[3]-1
		for t := 0; t < 2; t++ {
			for x := x0; x <= x1; x++ {
				vmcCmpSetIn(out, x, y0+t, w, h)
				vmcCmpSetIn(out, x, y1-t, w, h)
			}
			for y := y0; y <= y1; y++ {
				vmcCmpSetIn(out, x0+t, y, w, h)
				vmcCmpSetIn(out, x1-t, y, w, h)
			}
		}
	}
	return out
}

func vmcCmpSetIn(img *image.NRGBA, x, y, w, h int) {
	if x >= 0 && y >= 0 && x < w && y < h {
		img.SetNRGBA(x, y, vmcCmpChangeRed)
	}
}

// ---------- the score against a target ----------

// vmcScore is each view's score against its target (rig.Targets, whose files are under the ledger's folder),
// 0 to 1 with 3 decimals, from the views in views: nil when no view has a target. vmcScoreNotes says what it
// couldn't score.
func vmcScore(rig VMCRig, ledger, views string) map[string]float64 {
	s, _ := vmcScoreNotes(rig, ledger, views)
	return s
}

// vmcScoreNotes is vmcScore, and in words what it couldn't score and why. With an outline (a mask, white the
// thing), a view's score is how well the clay's silhouette and the outline overlap (intersection over union);
// with only a target picture (a page's or a picture's), how alike the two look in grey.
func vmcScoreNotes(rig VMCRig, ledger, views string) (map[string]float64, []string) {
	out := map[string]float64{}
	var notes []string
	for _, t := range rig.Targets {
		clayPath := filepath.Join(views, vmcFileName(t.View)+".clay.png")
		if !fileExists(clayPath) {
			continue
		}
		clay, err := vmcReadPNG(clayPath)
		if err != nil {
			notes = append(notes, fmt.Sprintf("The %s view couldn't be scored: %v.", t.View, err))
			continue
		}
		switch {
		case t.Outline != "":
			mask, err := vmcDecodeTarget(vmcTargetFile(ledger, t.Outline))
			if err != nil {
				notes = append(notes, fmt.Sprintf("The %s view's outline couldn't be read (%v), so it wasn't scored.", t.View, err))
				continue
			}
			if !vmcCmpSameShape(mask.Rect.Size(), clay.Rect.Size()) {
				notes = append(notes, fmt.Sprintf("The %s view's outline is %d × %d pixels, not the view's shape (%d × %d), so it wasn't scored.",
					t.View, mask.Rect.Dx(), mask.Rect.Dy(), clay.Rect.Dx(), clay.Rect.Dy()))
				continue
			}
			if s, ok := vmcCmpOverlap(clay, mask); ok {
				out[t.View] = s
			}
		case t.Image != "" && (rig.Kind == "page" || rig.Kind == "picture"):
			target, err := vmcDecodeTarget(vmcTargetFile(ledger, t.Image))
			if err != nil {
				notes = append(notes, fmt.Sprintf("The %s view's target couldn't be read (%v), so it wasn't scored.", t.View, err))
				continue
			}
			s, part := vmcCmpLikeness(clay, target)
			out[t.View] = s
			if part < 0.99 {
				notes = append(notes, fmt.Sprintf("The %s view and its target aren't the same shape, so only their top %d%% was compared.", t.View, int(math.Round(part*100))))
			}
		}
	}
	if len(out) == 0 {
		return nil, notes
	}
	return out, notes
}

// vmcCmpSameShape says two pictures' sides are in the same proportion, within 1%.
func vmcCmpSameShape(a, b image.Point) bool {
	if a.X <= 0 || a.Y <= 0 || b.X <= 0 || b.Y <= 0 {
		return false
	}
	return math.Abs(float64(a.X)*float64(b.Y)/(float64(a.Y)*float64(b.X))-1) <= 0.01
}

// vmcCmpOverlap is the intersection over union of the clay's silhouette (alpha over 127) and the mask (white over
// 127), the mask scaled to the clay's size; false when both are empty.
func vmcCmpOverlap(clay, mask *image.NRGBA) (float64, bool) {
	w, h := clay.Rect.Dx(), clay.Rect.Dy()
	white := vmcCmpMaskAt(mask, w, h)
	inter, union := 0, 0
	for i := 0; i < w*h; i++ {
		a := clay.Pix[i*4+3] > 127
		m := white[i]
		if a && m {
			inter++
		}
		if a || m {
			union++
		}
	}
	if union == 0 {
		return 0, false
	}
	return math.Round(float64(inter)/float64(union)*1000) / 1000, true
}

// vmcCmpMaskAt is a mask (white over 127, see-through parts not white) scaled to w × h: each pixel from the
// average of the mask's pixels it covers.
func vmcCmpMaskAt(mask *image.NRGBA, w, h int) []bool {
	mw, mh := mask.Rect.Dx(), mask.Rect.Dy()
	val := func(x, y int) float64 {
		p := mask.Pix[(y*mw+x)*4:]
		return (float64(p[0]) + float64(p[1]) + float64(p[2])) / 3 * float64(p[3]) / 255
	}
	out := make([]bool, w*h)
	k := max(1, min(8, (mw+w-1)/w, (mh+h-1)/h)) // samples a side
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			sum := 0.0
			for sy := 0; sy < k; sy++ {
				my := min(mh-1, int((float64(y)+(float64(sy)+0.5)/float64(k))*float64(mh)/float64(h)))
				for sx := 0; sx < k; sx++ {
					mx := min(mw-1, int((float64(x)+(float64(sx)+0.5)/float64(k))*float64(mw)/float64(w)))
					sum += val(mx, my)
				}
			}
			out[y*w+x] = sum/float64(k*k) > 127
		}
	}
	return out
}

// vmcCmpLikeness is how alike two pictures look: 1 less the mean difference of their greys (each laid over mid
// grey and scaled to 256 pixels wide), over the rows both have. part is the share of the taller one compared.
func vmcCmpLikeness(a, b *image.NRGBA) (score, part float64) {
	ga, ha := vmcCmpGreyAt(a, 256)
	gb, hb := vmcCmpGreyAt(b, 256)
	rows := min(ha, hb)
	if rows == 0 {
		return 0, 0
	}
	sum := 0.0
	for i := 0; i < rows*256; i++ {
		sum += math.Abs(ga[i] - gb[i])
	}
	score = 1 - sum/float64(rows*256)/255
	return math.Round(math.Max(0, score)*1000) / 1000, float64(rows) / float64(max(ha, hb))
}

// vmcCmpGreyAt is a picture in grey (laid over mid grey), w pixels wide: each pixel the average of the pixels it
// covers, or the nearest one where it's made larger.
func vmcCmpGreyAt(img *image.NRGBA, w int) ([]float64, int) {
	iw, ih := img.Rect.Dx(), img.Rect.Dy()
	if iw <= 0 || ih <= 0 {
		return nil, 0
	}
	h := max(1, int(math.Round(float64(ih)*float64(w)/float64(iw))))
	out := make([]float64, w*h)
	for oy := 0; oy < h; oy++ {
		y0, y1 := oy*ih/h, max((oy+1)*ih/h, oy*ih/h+1)
		for ox := 0; ox < w; ox++ {
			x0, x1 := ox*iw/w, max((ox+1)*iw/w, ox*iw/w+1)
			sum, n := 0.0, 0.0
			for y := y0; y < y1; y++ {
				for x := x0; x < x1; x++ {
					p := img.Pix[(y*iw+x)*4:]
					sum += 0.299*float64(vmcCmpOverGrey(p[0], p[3])) + 0.587*float64(vmcCmpOverGrey(p[1], p[3])) + 0.114*float64(vmcCmpOverGrey(p[2], p[3]))
					n++
				}
			}
			out[oy*w+ox] = sum / n
		}
	}
	return out, h
}
