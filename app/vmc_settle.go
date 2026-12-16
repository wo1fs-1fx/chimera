package main

// What's settled (docs/vmc-plan.md, section 3), the ratchet (section 8) and settling by hand. vmc.go's Snap,
// SettleByHand and Unsettle call these holding the ledger's lock, and save settled.json after; a round the
// ratchet rejects has its settling undone there.
//
// This is the check that doesn't depend on any model remembering anything: fixes the person accepted become
// settlements, and a later round that changes one without being asked is caught, with the request that
// settled it. The rule, kept simple on purpose:
//
//   - A part the request names (words or markup, already turned into part names) that then changes in that
//     round is a fix on request: a candidate.
//   - When the next request doesn't name it again, the person accepted the fix and it settles: its state then
//     is the settled one, its state before the rejected one. Named again, it isn't accepted (this round's
//     change, if any, is the new candidate).
//   - A settled part that later changes when the request doesn't name it is a broken settlement, worst when
//     its state is now closer to the one the person rejected ("back"). It stays broken, round after round,
//     until it's put back or unsettled.
//   - A part that moved only because the part it hangs from moved ("followed") hasn't changed: the states
//     kept for it move with it.
//   - Settled by hand (a part as it is, or a value with a tolerance), it holds until it's unsettled by hand:
//     naming it in a request doesn't free it.
//
// What the rule needed beyond the plan's words, each decided because the alternative loses a settlement or
// cries wolf on the person's own wishes:
//
//   - A settled part the request names is free for that round, not unsettled for good: it's taken off only
//     when it ends the round different from its settled state (a change on request, which becomes the new
//     candidate, or a break from an earlier round the person has now named, whose state now becomes the
//     candidate). Named but untouched, it stays settled. Word matching names parts in passing ("make the
//     arm as long as the boom"), and losing the boom's settlement to that would let round 12 undo round 4.
//   - A round with no request (a forced snap) accepts nothing: no one said yes. A request that asks for
//     something without naming a part ("make it a bit longer") accepts the fixes it didn't change; a fix it
//     changed waits, as the part now is, since "it" most likely meant that part. A request that only praises
//     or keeps ("looks good, thanks") accepts every fix as the person saw it: a fix changed again in that
//     round is then a break. Markup that landed on no part accepts nothing: it may be about a fix, drawn just
//     off it.
//   - A part the words speak of only to keep it or praise it ("don't touch the boom", "the boom looks perfect
//     now": round.Asked.Kept) isn't asked about: a fix of it waiting is accepted as the person saw it, and a
//     settled one stays guarded (changed, it breaks). Naming it to ask for a change is what frees it.
//   - A part asked about that didn't change stays open while the person keeps asking about it, or asks for
//     something without naming a part ("do it": then its change is the fix). A request about other parts
//     means they've moved on, and words that keep it ("the counterweight is fine") withdraw it: it's no longer
//     open. A part that changes in a round that didn't ask for it is never its fix (a model reading "Open"
//     as a to-do would otherwise settle its own change). Requests still open are kept in settled.json's
//     candidates with no After yet (vmcCandidateIsFix tells the two apart), so they're copied into each round
//     and undone with a rejected round exactly as the candidates are.
//   - Judged with the comparison's own scene size (vmcCompareScale), so a change the round's comparison
//     doesn't see is never a break, nor the other way round.
//   - A settled part that changed with a part the round asked about (touching it, or hanging from it, or
//     through one more part that changed too) was most likely changed to make the asked change work: the stick
//     raised so the asked bucket stops sinking. It isn't broken: it's said as changed with the asked part, and
//     settled again as it now is (its state before kept). Telling a model to put such a part back undid the
//     asked fix every time it did (the regression study, tests/vmc/ab). Changed back toward what the person
//     rejected, kept by the person's words or settled by hand, it breaks still, said as a question. A break
//     near a part the round asked about is said as a question too; one with nothing asked near it, plainly.
//   - The asked part's twin, changed the same way, touching it or not, changed with it too: the rear handrail
//     lowered by the same 5 cm "to match" the asked front one (vmcStTwinFor). Told to put it back, the study's
//     model put it back and undid the asked fix with it, and both rails floated (its rerun,
//     tests/vmc/ab/REPORT-2.md). A twin is a part whose name is the asked part's but for a side or a number,
//     made the same change by the same amounts, and only when few parts made that change: a whole subject
//     moved, or most of it moved as one, still breaks every settled part it moved, and a part of another name
//     that happens to move as far breaks too.
//   - A fix settled because the next request didn't name it is settled by the person's silence; one they
//     praised or kept in words ("the boom looks perfect now", "looks good"), or approved by hand, is approved.
//
// Lengths in metres (Blender) or CSS pixels (pages), angles in degrees. What counts as a change is
// vmcPartChanges's (vmc_part.go), the same comparison the round's own changes come from.

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"sort"
	"strings"
	"unicode"
)

const (
	// A value kept by hand "within 0" still allows a measuring's noise, as vmcPartChanges does.
	vmcSettleFloorM   = 0.001 // metres
	vmcSettleFloorPx  = 2.0   // page pixels
	vmcSettleFloorDeg = 0.5   // degrees
	// vmcRatchetSlack: a round scoring at most this much below the best is still kept, since outlines and
	// renders wobble a little from round to round.
	vmcRatchetSlack = 0.01
	// vmcRequestMax is how much of a request is kept with a fix: a chat's request is the person's whole
	// message, so a long one keeps the sentence that names the part.
	vmcRequestMax = 160
)

// vmcSettleKeys are the values a settlement by hand can keep: a part's size, its box's sides, its place,
// and its angles (the world Euler angles in degrees, as Blender shows them).
var vmcSettleKeys = []string{
	"dims.x", "dims.y", "dims.z",
	"box.min.x", "box.min.y", "box.min.z", "box.max.x", "box.max.y", "box.max.z",
	"loc.x", "loc.y", "loc.z",
	"angle.x", "angle.y", "angle.z",
}

// What a round's request does to the fixes waiting to be accepted.
const (
	vmcReqNone   = iota // no request at all: a forced snap, or one by hand with nothing asked
	vmcReqNoPart        // a request that asks for something but names no part ("make it a bit longer")
	vmcReqParts         // a request that names parts
	vmcReqKeep          // words that only praise or keep ("looks good, thanks", "the boom is perfect")
)

// vmcSettleRound applies the settle rule to a new round. round.Asked.Parts is what was asked, as parts;
// round.Changes is what changed since round.Base (Asked and Followed set); s.Prev is round.Base's facts
// (nil, or empty with nil Parts and Views, when they couldn't be read), cur this round's. It fills
// round.Settled, Unsettled, Broken, Open and Notes, marks each change of a settled part with the round it
// settled in, and changes s.Settled and s.Candidates; Snap saves them.
func vmcSettleRound(s *VMCSettledFile, round *VMCRound, cur VMCFacts) {
	// Spaces kept empty (vmc_grid.go) are no parts: the rule below never sees them, and they're checked
	// against the round's cube grid on their own.
	var empties []VMCSettled
	s.Settled = slices.DeleteFunc(s.Settled, func(se VMCSettled) bool {
		if vmcEmptySettled(se) {
			empties = append(empties, se)
			return true
		}
		return false
	})
	st := vmcStartSettling(s, round, cur)
	st.followRenames()
	st.moveWithParents()
	st.followBackdrops()
	st.followContents()
	st.followWholeMove()
	st.acceptFixes()
	st.freeNamed()
	st.coupleWithAsked()
	st.check()
	st.askedThisRound()
	st.finish()
	vmcCheckEmpties(empties, round, cur)
	s.Settled = append(s.Settled, empties...)
}

// vmcSettling is one round being settled.
type vmcSettling struct {
	s         *VMCSettledFile
	round     *VMCRound
	units     string
	scale     float64
	prevKnown bool                   // the base round's facts were read, so a part missing from them wasn't there
	prev, cur map[string]VMCPart     // the base round's parts and this round's, by name
	own       map[string][]VMCChange // each part's own changes this round (not ones it made moving with another)
	with      map[string]string      // a part that moved with another this round: that part
	behind    map[string]string      // a page's landmark whose background changed only as another's did: that one
	renamed   map[string]string      // old name to new, this round
	asked     map[string]bool        // the parts the request names, under their names now
	coupled   map[string]string      // a part that changed with an asked part this round: that part
	twins     map[string]bool        // of them, the ones that only made the same change as their twin (vmcStTwinFor)
	backdrop  map[string]bool        // the scene's backdrops (a ground, a sky): nothing couples through them
	shifted   bool                   // every part of the subject moved the same this round (vmcStCommonShift)
	kept      map[string]bool        // the parts its words keep or praise (never asked ones), under their names now
	request   int                    // vmcReqNone, vmcReqNoPart, vmcReqParts or vmcReqKeep
	held      bool                   // the request accepts nothing
	whole     bool                   // the whole subject moved together, as asked: no part changed itself
	stillOpen []VMCCandidate         // requests from earlier rounds still open after this one
	open      []string               // this round's lines for round.Open
	done      map[string]bool        // parts this round's request named that already have their outcome
}

func vmcStartSettling(s *VMCSettledFile, round *VMCRound, cur VMCFacts) *vmcSettling {
	var prev VMCFacts
	if s.Prev != nil {
		prev = *s.Prev
	}
	st := &vmcSettling{s: s, round: round,
		prevKnown: s.Prev != nil && (prev.Parts != nil || prev.Views != nil),
		prev:      vmcStParts(prev.Parts), cur: vmcStParts(cur.Parts),
		own: map[string][]VMCChange{}, with: map[string]string{}, behind: map[string]string{}, renamed: map[string]string{},
		asked: map[string]bool{}, kept: map[string]bool{}, done: map[string]bool{}}
	st.units = cur.Units
	if st.units == "" {
		st.units = prev.Units
	}
	if st.units == "" {
		st.units = "m"
	}
	st.scale = vmcCompareScale(prev, cur) // the comparison's own (vmcCompare), so the two never disagree
	st.backdrop = vmcBackdrops(cur)
	for name := range vmcBackdrops(prev) {
		st.backdrop[name] = true
	}
	_, st.shifted = vmcStCommonShift(st.prev, st.cur, st.backdrop, st.scale)
	for _, c := range round.Changes {
		switch {
		case c.Followed != "" && c.Kind == "restyled":
			st.behind[c.Part] = c.Followed // it shows another's new background: no change of its own, nor a move
		case c.Followed != "":
			st.with[c.Part] = c.Followed
		default:
			st.own[c.Part] = append(st.own[c.Part], c)
		}
	}
	a := round.Asked
	for _, p := range a.Parts {
		st.asked[p] = true
	}
	for _, p := range a.Kept {
		if !st.asked[p] {
			st.kept[p] = true
		}
	}
	words := strings.TrimSpace(a.Words)
	switch {
	case words == "" && len(a.Parts) == 0 && len(a.Markup) == 0:
		st.request = vmcReqNone
	case len(a.Parts) > 0:
		st.request = vmcReqParts
	case words == "" || vmcCmpReadRequest(words, vmcAllParts(prev.Parts, cur.Parts)).asks:
		st.request = vmcReqNoPart // markup alone, or words that ask without naming a part
	default:
		st.request = vmcReqKeep
	}
	// Snap says "markup" only when the markup named parts: markup that named none may be about a fix,
	// drawn just off it, so it says yes to nothing.
	markupUnread := len(a.Markup) > 0 && a.By != "markup"
	st.held = st.request == vmcReqNone || markupUnread
	if markupUnread && st.waiting() {
		st.note("Your markup didn't land on any part, so nothing was accepted this round: the fixes waiting are still waiting.")
	}
	return st
}

// waiting says whether any fix is waiting to be accepted.
func (st *vmcSettling) waiting() bool {
	return slices.ContainsFunc(st.s.Candidates, vmcCandidateIsFix)
}

func (st *vmcSettling) note(format string, args ...any) {
	if n := fmt.Sprintf(format, args...); !slices.Contains(st.round.Notes, n) {
		st.round.Notes = append(st.round.Notes, n)
	}
}

// changed says whether part changed this round on its own (moving with another doesn't count, nor does a
// rename, nor going along with the whole subject as asked: the part is as it was).
func (st *vmcSettling) changed(part string) bool {
	if st.whole {
		return false
	}
	return slices.ContainsFunc(st.own[part], func(c VMCChange) bool { return c.Kind != "renamed" })
}

// before is part's state in the base round: a part that wasn't there is empty but for its name; with the
// base round's facts unread, it's unknown (empty, no name).
func (st *vmcSettling) before(part string) VMCPart {
	if !st.prevKnown {
		return VMCPart{}
	}
	if p, ok := st.prev[part]; ok {
		return p
	}
	for old, now := range st.renamed {
		if now == part {
			if p, ok := st.prev[old]; ok {
				return p
			}
		}
	}
	return VMCPart{Name: part}
}

// now is part's state this round: a part that's gone is empty but for its name (it doesn't render, it has
// no box).
func (st *vmcSettling) now(part string) VMCPart {
	if p, ok := st.cur[part]; ok {
		return p
	}
	return VMCPart{Name: part}
}

func (st *vmcSettling) byHand(part string) (VMCSettled, bool) {
	for _, se := range st.s.Settled {
		if se.Part == part && se.Key == "" && se.By == "hand" {
			return se, true
		}
	}
	return VMCSettled{}, false
}

// ---------- the steps, in order ----------

// followRenames: a part renamed this round keeps its settlements and candidates under its new name, and a
// request that named it by its old name named it.
func (st *vmcSettling) followRenames() {
	for _, c := range st.round.Changes {
		if c.Kind != "renamed" || c.Part == "" {
			continue
		}
		if old := vmcStRenamedFrom(c, st.prev, st.cur); old != "" && old != c.Part {
			st.renamed[old] = c.Part
		}
	}
	for old, now := range st.renamed {
		for i := range st.s.Settled {
			se := &st.s.Settled[i]
			if se.Part != old {
				continue
			}
			se.Part = now
			se.Settled = vmcStRenamedPart(se.Settled, now)
			if se.Rejected != nil {
				r := vmcStRenamedPart(*se.Rejected, now)
				se.Rejected = &r
			}
		}
		for i := range st.s.Candidates {
			c := &st.s.Candidates[i]
			if c.Part == old {
				c.Part, c.Before, c.After = now, vmcStRenamedPart(c.Before, now), vmcStRenamedPart(c.After, now)
			}
		}
		if st.asked[old] {
			st.asked[now] = true
		}
		if st.kept[old] && !st.asked[now] {
			st.kept[now] = true
		}
	}
}

// moveWithParents: moving with the part it hangs from is no change of a part's own, so the states kept for
// it (settled, rejected, a fix's before and after) move as it did, and what's left to compare is what it
// did itself. A value kept by hand is the person's own number and stays as it was.
func (st *vmcSettling) moveWithParents() {
	var kept []string
	for _, se := range st.s.Settled {
		kept = vmcAddName(kept, se.Part)
	}
	for _, c := range st.s.Candidates {
		kept = vmcAddName(kept, c.Part)
	}
	for _, part := range kept {
		from, to, own, ok := st.motion(part)
		if !ok {
			continue
		}
		sized := slices.ContainsFunc(st.own[part], func(c VMCChange) bool { return c.Kind == "resized" || c.Kind == "reshaped" })
		move := func(p VMCPart) VMCPart {
			if p.Name == "" || vmcSettleAbsent(p) {
				return p
			}
			return vmcStMovedWith(p, from, to, own, own && !sized)
		}
		for i := range st.s.Settled {
			se := &st.s.Settled[i]
			if se.Part != part || se.Key != "" {
				continue
			}
			se.Settled = move(se.Settled)
			if se.Rejected != nil {
				r := move(*se.Rejected)
				se.Rejected = &r
			}
		}
		for i := range st.s.Candidates {
			c := &st.s.Candidates[i]
			if c.Part == part {
				c.Before, c.After = move(c.Before), move(c.After)
			}
		}
	}
}

// followBackdrops: a page's landmark whose background changed only as the one it's in did (the comparison's
// "restyled: … as X's background changed": X's own background changed behind it) didn't change its own, so the
// states kept for it show what's behind it now, as the states of a part that moved with the one it hangs from
// move with it. Its own font and colours still have to hold: a state whose own background (OwnBg) isn't the
// one it has now keeps its own, and a see-through text colour follows only when its own is the same too. A
// broken settlement kept before own colours were measured is left as it is: what broke may be its background.
func (st *vmcSettling) followBackdrops() {
	for _, part := range vmcStSortedKeys(st.behind) {
		now, ok := st.cur[part]
		if !ok {
			continue
		}
		show := func(p VMCPart) VMCPart {
			if p.Name == "" || vmcSettleAbsent(p) || p.OwnBg != "" && p.OwnBg != now.OwnBg {
				return p
			}
			p.Bg = now.Bg
			if vmcCmpOwnSame(p.OwnColor, now.OwnColor) {
				p.Color = now.Color
			}
			return p
		}
		for i := range st.s.Settled {
			se := &st.s.Settled[i]
			if se.Part != part || se.Key != "" || se.State == "broken" && se.Settled.OwnBg == "" {
				continue
			}
			se.Settled = show(se.Settled)
			if se.Rejected != nil {
				r := show(*se.Rejected)
				se.Rejected = &r
			}
		}
		for i := range st.s.Candidates {
			if c := &st.s.Candidates[i]; c.Part == part {
				c.Before, c.After = show(c.Before), show(c.After)
			}
		}
	}
}

// followContents: a page's landmark that holds others grows, shrinks or moves when what's inside it changes
// (a heading's new words wrap to another line, a button grows): that isn't a change of its own. So a settled
// landmark whose only changes this round are of size and place, and which holds a landmark that changed this
// round, is settled as it now is in size and place, when its contents explain it (contentsExplain: the room
// round them is as it was); its words, colours and font still have to hold. Without it a settled section
// broke at every change inside it; with no check of the room, a section put back to the height the person
// rejected (its own padding) excused itself by the heading inside it, which its padding had moved.
func (st *vmcSettling) followContents() {
	if st.units != "px" {
		return
	}
	inside := map[string]bool{} // the landmarks that hold a landmark with a change of its own this round
	for part, cs := range st.own {
		if len(cs) == 0 {
			continue
		}
		seen := map[string]bool{part: true}
		for p := st.cur[part].Parent; p != "" && !seen[p]; p = st.cur[p].Parent {
			seen[p] = true
			inside[p] = true
		}
	}
	for i := range st.s.Settled {
		se := &st.s.Settled[i]
		if se.Key != "" || se.State == "broken" || !inside[se.Part] || len(st.own[se.Part]) == 0 {
			continue
		}
		if slices.ContainsFunc(st.own[se.Part], func(c VMCChange) bool { return c.Kind != "moved" && c.Kind != "resized" }) {
			continue
		}
		now, ok := st.cur[se.Part]
		was, ok2 := st.prev[se.Part]
		if !ok || !ok2 || !vmcStContentsExplain(st.prev, st.cur, se.Part, was, now) {
			continue
		}
		se.Settled.Box, se.Settled.Dims, se.Settled.Loc = now.Box, now.Dims, now.Loc
	}
}

// vmcStContentsExplain says whether a landmark's change of size and place between two rounds is its
// contents': the room round what's inside it (from the box round the landmarks inside it to its own box, at
// the top, bottom and sides) is as it was, within 2 px. A section whose padding changed has more or less room
// round the same contents: that's its own change.
func vmcStContentsExplain(prev, cur map[string]VMCPart, part string, was, now VMCPart) bool {
	in0, ok0 := vmcStInsideBox(prev, part)
	in1, ok1 := vmcStInsideBox(cur, part)
	if !ok0 || !ok1 {
		return false
	}
	for axis := 0; axis < 2; axis++ {
		if math.Abs((in1[0][axis]-now.Box[0][axis])-(in0[0][axis]-was.Box[0][axis])) > vmcPartPixMin ||
			math.Abs((now.Box[1][axis]-in1[1][axis])-(was.Box[1][axis]-in0[1][axis])) > vmcPartPixMin {
			return false
		}
	}
	return true
}

// vmcStInsideBox is the box round the landmarks inside part (at any depth) in one round's parts.
func vmcStInsideBox(parts map[string]VMCPart, part string) ([2][3]float64, bool) {
	var in []VMCPart
	for _, p := range parts {
		if p.Name == part || !vmcCmpHasBox(p) {
			continue
		}
		seen := map[string]bool{p.Name: true}
		for q := p.Parent; q != "" && !seen[q]; q = parts[q].Parent {
			if q == part {
				in = append(in, p)
				break
			}
			seen[q] = true
		}
	}
	if len(in) == 0 {
		return [2][3]float64{}, false
	}
	return vmcUnionBox(in), true
}

// followWholeMove: everything that renders moved the same way and nothing else changed, as the request asked
// ("move the whole excavator back a metre"): the settled parts went with the whole, so the states kept for
// them move too. Unasked, each settled part's move is a break (the brief says them together).
func (st *vmcSettling) followWholeMove() {
	if len(st.round.Asked.Parts) > 0 || !vmcWordsMoveTheWhole(st.round.Asked.Words) {
		return
	}
	d, ok := vmcStWholeMove(st.prev, st.cur, st.scale)
	if !ok {
		return
	}
	for _, cs := range st.own {
		for _, c := range cs {
			if c.Kind != "moved" && c.Kind != "out" {
				return // something changed besides the move: the parts' own changes stand
			}
		}
	}
	st.whole = true
	shift := func(p VMCPart) VMCPart {
		if p.Name == "" || vmcSettleAbsent(p) {
			return p
		}
		p.Loc = vmcStAdd(p.Loc, d)
		if p.Box != ([2][3]float64{}) {
			p.Box = [2][3]float64{vmcStAdd(p.Box[0], d), vmcStAdd(p.Box[1], d)}
		}
		return p
	}
	for i := range st.s.Settled {
		se := &st.s.Settled[i]
		if se.Key != "" || st.with[se.Part] != "" {
			continue // a value by hand is the person's own number; one that went with its parent has moved already
		}
		se.Settled = shift(se.Settled)
		if se.Rejected != nil {
			r := shift(*se.Rejected)
			se.Rejected = &r
		}
	}
	for i := range st.s.Candidates {
		if c := &st.s.Candidates[i]; st.with[c.Part] == "" {
			c.Before, c.After = shift(c.Before), shift(c.After)
		}
	}
	st.note("Everything moved %s together, as asked: the settled parts went with it.", strings.TrimPrefix(vmcCmpMoveWords(d, vmcPartMoveMin), "moved "))
}

// vmcStWholeMove is the move every part that renders made together between two rounds, when they all made
// the same one (within a part's noise), none was added, removed or turned, and none changed size: a whole
// subject moved, not its parts.
func vmcStWholeMove(prev, cur map[string]VMCPart, scale float64) ([3]float64, bool) {
	var d [3]float64
	n := 0
	for name, b := range prev {
		a, ok := cur[name]
		if !b.Render && !a.Render {
			continue
		}
		if !ok || b.Render != a.Render || !vmcCmpHasBox(a) || !vmcCmpHasBox(b) || vmcAngleBetween(b.Rot, a.Rot) > vmcPartTurnMin {
			return d, false
		}
		tol := vmcMoveTol(scale, b, a)
		if vmcStDist(vmcCmpBoxDims(a), vmcCmpBoxDims(b)) > tol {
			return d, false
		}
		m := vmcStSub(vmcStBoxMid(a.Box), vmcStBoxMid(b.Box))
		if n == 0 {
			d = m
		} else if vmcStDist(m, d) > tol {
			return d, false
		}
		n++
	}
	for name, a := range cur {
		if _, ok := prev[name]; !ok && a.Render {
			return d, false
		}
	}
	return d, n >= 2 && vmcCmpLen(d) > vmcMoveTol(scale)
}

// motion is how the states kept for a part move this round: from and to are two states of the part whose
// motion they follow. When it moved only with the part it hangs from (the comparison's "followed"), that's
// the part itself (own: its move, turn and size changes went with it); when it moved or turned on its own as
// well, it's the part it hangs from, whose move isn't its own, which leaves its own to be seen. Otherwise
// nothing moves them: a part that changed nothing kept its place, and one whose parent stayed put moved
// only on its own.
func (st *vmcSettling) motion(part string) (from, to VMCPart, own, ok bool) {
	placed := slices.ContainsFunc(st.own[part], func(c VMCChange) bool { return c.Kind == "moved" || c.Kind == "turned" })
	name := part
	switch {
	case st.with[part] != "" && !placed:
	case placed:
		name = st.with[part]
		if name == "" {
			name = st.cur[part].Parent
		}
		if name == "" || name == part {
			return VMCPart{}, VMCPart{}, false, false
		}
	default:
		return VMCPart{}, VMCPart{}, false, false
	}
	from = st.before(name)
	to, ok = st.cur[name]
	if !ok || from.Name == "" || vmcSettleAbsent(from) {
		return VMCPart{}, VMCPart{}, false, false
	}
	if name != part && st.units == "px" {
		// A page's parent moved as the comparison says it did (vmcCmpPartXform): a section grown at its
		// bottom didn't move, so its heading's own 3 px is 3 px, not its box's middle sliding 100 px.
		t, ok := vmcCmpPartXform(from, to, "px")
		if !ok || t.move == ([2]float64{}) {
			return VMCPart{}, VMCPart{}, false, false
		}
		from = VMCPart{Name: name, Rot: [4]float64{1, 0, 0, 0}}
		to = from
		to.Loc = [3]float64{t.move[0], t.move[1], 0}
		return from, to, false, true
	}
	if name != part && vmcStDist(from.Loc, to.Loc) < 1e-9 && vmcAngleBetween(from.Rot, to.Rot) < 1e-6 {
		return VMCPart{}, VMCPart{}, false, false // its parent stayed put: all it did is its own
	}
	return from, to, name == part, true
}

// acceptFixes: the earlier rounds' fixes this round's request doesn't name settle. One named again isn't
// accepted; one the words keep or praise is, whatever else the round did, as the person saw it; with no one
// saying yes they wait (a fix this round changed again waits as the part now is).
func (st *vmcSettling) acceptFixes() {
	var keep []VMCCandidate
	for _, c := range st.s.Candidates {
		switch {
		case !vmcCandidateIsFix(c):
			keep = append(keep, c) // a request still open: askedThisRound looks after it
		case st.asked[c.Part]:
			// Named again: the person wasn't happy with it. This round's change, if any, is the new candidate.
		case st.kept[c.Part] && !st.changed(c.Part):
			// "The boom looks perfect now": a yes, though markup that landed on no part held the rest. (Changed
			// this round, it's judged as any fix: a request naming other parts settles it as the person saw it,
			// so the change breaks it; "make the whole thing darker" may have asked for the change.)
			st.settleAccepted(c, true)
		case st.held || st.request == vmcReqNoPart && st.changed(c.Part):
			if st.changed(c.Part) {
				c.After, c.Round = st.now(c.Part), st.round.N
			}
			keep = append(keep, c)
		default:
			// Approved when the words praised or kept it, or praised the round naming no part ("looks good");
			// else settled by the person's silence (a request about other parts didn't name it).
			st.settleAccepted(c, st.kept[c.Part] || st.request == vmcReqKeep && len(st.kept) == 0)
		}
	}
	st.s.Candidates = keep
}

func (st *vmcSettling) settleAccepted(c VMCCandidate, approved bool) {
	if _, ok := st.byHand(c.Part); ok {
		return // the person's own settlement of it stands
	}
	st.s.Settled = slices.DeleteFunc(st.s.Settled, func(se VMCSettled) bool {
		return se.Part == c.Part && se.Key == "" && se.By != "hand"
	})
	var rejected *VMCPart
	if c.Before.Name != "" {
		b := c.Before
		rejected = &b
	}
	st.s.Settled = append(st.s.Settled, VMCSettled{Part: c.Part, Since: c.Round, Request: c.Request,
		Settled: c.After, Rejected: rejected, By: "accepted", State: "holds", Silent: !approved})
	st.round.Settled = vmcAddName(st.round.Settled, c.Part)
}

// freeNamed: a part settled by acceptance that this round's request names is free for this round. It's
// taken off when it ends the round different from its settled state: changed on request (askedThisRound
// makes that change the new candidate), or broken in an earlier round and named now (its state now is the
// candidate, its settled state the one given up). Named but as it was settled, it stays settled.
func (st *vmcSettling) freeNamed() {
	var keep []VMCSettled
	for _, se := range st.s.Settled {
		if se.By == "hand" || se.Key != "" || !st.asked[se.Part] {
			keep = append(keep, se)
			continue
		}
		if holds, _, _ := vmcCheckSettled(se, st.cur, st.scale, st.units); holds {
			// As it was settled (left as it was, or put back as asked): it stays settled, no new fix.
			st.done[se.Part] = true
			if !st.changed(se.Part) {
				st.openLine(se.Part, fmt.Sprintf("asked in round %d%s, not changed; it's still settled since round %d",
					st.round.N, vmcStQuoted(st.requestFor(se.Part)), se.Since))
			}
			keep = append(keep, se)
			continue
		}
		st.round.Unsettled = vmcAddName(st.round.Unsettled, se.Part)
		if !st.changed(se.Part) {
			st.done[se.Part] = true
			st.addCandidate(VMCCandidate{Part: se.Part, Round: st.round.N, Request: st.requestFor(se.Part),
				Before: se.Settled, After: st.now(se.Part)})
		}
	}
	st.s.Settled = keep
}

// coupleWithAsked: a settled part that changed with a part the request asked about (vmcStCoupled) is settled
// again as it now is in place, turn, size and shape, the state before kept (Was), and the round says so: the
// asked change most likely needed it, or the part was made to match it. Its paint, style and words still have
// to hold. Not for a part changed back toward what the person rejected, one the words keep, one settled by
// hand, or one already broken (a break from before isn't forgiven by changing the part again): those break
// (check), said as a question. Each change of a part that went with an asked one says which.
func (st *vmcSettling) coupleWithAsked() {
	st.coupled, st.twins = st.coupledParts()
	for i := range st.round.Changes {
		c := &st.round.Changes[i]
		if p := st.coupled[c.Part]; p != "" && !c.Asked && c.Followed == "" {
			c.With = p
		}
	}
	for i := range st.s.Settled {
		se := &st.s.Settled[i]
		with := st.coupled[se.Part]
		if with == "" || se.Key != "" || se.By == "hand" || se.State == "broken" || st.kept[se.Part] {
			continue
		}
		now, ok := st.cur[se.Part]
		holds, change, back := vmcCheckSettled(*se, st.cur, st.scale, st.units)
		if !ok || holds || back {
			continue
		}
		old := se.Settled
		se.Settled = vmcStShapeOf(se.Settled, now)
		se.Was, se.CoupledIn, se.With = &old, st.round.N, with
		// Said by the change of place, turn, size and shape alone (a change of its paint still breaks it).
		shape := *se
		shape.Settled = vmcStShapeOf(now, old)
		if _, words, _ := vmcCheckSettled(shape, st.cur, st.scale, st.units); words != "" {
			change = words
		}
		how := "as it is now"
		if holds, _, _ := vmcCheckSettled(*se, st.cur, st.scale, st.units); !holds {
			how = "in its new place and shape" // its paint or words changed too, which still has to hold
		}
		if st.twins[se.Part] {
			st.note("%s %s, the same as the asked %s: it stays settled (since round %d) %s.", se.Part, change, with, se.Since, how)
			continue
		}
		st.note("%s %s with the asked %s, which most likely needed it: it stays settled (since round %d) %s.", se.Part, change, with, se.Since, how)
	}
}

// coupledParts are the parts that changed this round with a part its request asked about (vmcStCoupled), and
// of them the asked parts' twins, made the same change and touching nothing that was (vmcStTwinFor).
func (st *vmcSettling) coupledParts() (map[string]string, map[string]bool) {
	return vmcStCoupled(st.asked, st.kept, st.backdrop, st.own, st.prev, st.cur, st.units, st.scale, st.shifted)
}

// vmcCoupledParts are the parts that changed in round with a part its request asked about, as the settle rule
// finds them (vmcStCoupled: touching it, hanging from it or it from them, or its twin changed the same way),
// under their names now and, renamed this round, their names before too. prev and cur are the facts of the
// round it's compared with and its own. The cube grid counts their places as asked (vmcCubesForRound), as the
// settle rule doesn't call their changes breaks: the stick shortened to lift the asked bucket went back and
// forth because the bucket was asked about.
func vmcCoupledParts(round VMCRound, prev, cur VMCFacts) []string {
	r := round
	r.Notes = slices.Clone(round.Notes) // starting to settle may say something: not to the round itself
	st := vmcStartSettling(&VMCSettledFile{Prev: &prev}, &r, cur)
	st.followRenames()
	coupled, _ := st.coupledParts()
	var out []string
	for _, name := range vmcStSortedKeys(coupled) {
		out = vmcAddName(out, name)
		for _, old := range vmcStSortedKeys(st.renamed) {
			if st.renamed[old] == name {
				out = vmcAddName(out, old)
			}
		}
	}
	return out
}

// nearAsked is the part the round asked about that part changed with (vmcStCoupled), else the asked part that
// changed this round nearest it, within a twentieth of the scene's size: its break is said as a question (the
// asked change may have needed it). "" for none, and for a part the request asked about itself or kept ("don't
// touch the boom" leaves no question).
func (st *vmcSettling) nearAsked(part string) string {
	if st.asked[part] || st.kept[part] || st.backdrop[part] {
		return ""
	}
	if p := st.coupled[part]; p != "" {
		return p
	}
	best, bestGap := "", math.Inf(1)
	for _, a := range vmcStSortedKeys(st.asked) {
		if a == part || st.backdrop[a] || !st.changed(a) || st.shifted && !vmcStChangedOtherThanMoved(st.own[a]) {
			continue
		}
		for _, x := range []VMCPart{st.prev[part], st.cur[part]} {
			for _, y := range []VMCPart{st.prev[a], st.cur[a]} {
				if !vmcCmpHasBox(x) || !vmcCmpHasBox(y) {
					continue
				}
				if g := vmcCmpBoxGap(x.Box, y.Box); g < bestGap {
					best, bestGap = a, g
				}
			}
		}
	}
	if best != "" && bestGap <= 0.05*st.scale {
		return best
	}
	return ""
}

// vmcStCoupled are the parts that changed this round with a part the request asked about, each with that
// part: touching it as they now are (vmcStTouch), or on its chain of parents (hanging from it, or it from
// them), or its twin made the same change (vmcStTwinFor), or so with a part that did, at most two steps from
// the asked part; changes of place, turn, size or shape (a change of paint isn't what an asked change needs).
// Only an asked part that changed itself this round: with no asked change made, nothing was made for one.
// When the whole subject moved together (shifted: vmcStCommonShift), that move is no one part's: only other
// changes count, so a machine moved unasked breaks every settled part, those beside the part asked about too.
// Touching only before the change isn't: a part moved off the one asked about wasn't moved for it (a boom
// shifted 35 cm off the cab window asked about). A part the words keep, that's asked about itself, or a
// backdrop (a ground touches everything) isn't one, nor couples others. twins are the parts coupled only as an
// asked part's twin (touching nothing that was): what they did is said as the same change, not one needed.
func vmcStCoupled(asked, kept, backdrop map[string]bool, own map[string][]VMCChange, prev, cur map[string]VMCPart, units string, scale float64, shifted bool) (map[string]string, map[string]bool) {
	kinds := func(cs []VMCChange) bool {
		return slices.ContainsFunc(cs, func(c VMCChange) bool {
			switch c.Kind {
			case "moved":
				return !shifted
			case "turned", "resized", "reshaped", "mirrored", "modifiers":
				return true
			}
			return false
		})
	}
	root := map[string]string{}
	var frontier []string
	for _, a := range vmcStSortedKeys(asked) {
		_, now := cur[a]
		_, was := prev[a]
		if (now || was) && !backdrop[a] && slices.ContainsFunc(own[a], func(c VMCChange) bool { return c.Kind != "renamed" }) &&
			(!shifted || vmcStChangedOtherThanMoved(own[a])) {
			root[a] = a
			frontier = append(frontier, a)
		}
	}
	var changed []string
	for _, name := range vmcStSortedKeys(own) {
		if asked[name] || kept[name] || backdrop[name] {
			continue
		}
		if kinds(own[name]) {
			changed = append(changed, name)
		}
	}
	hangs := func(q, a string) bool {
		for _, parts := range []map[string]VMCPart{prev, cur} {
			seen := map[string]bool{q: true}
			for p := parts[q].Parent; p != "" && !seen[p]; p = parts[p].Parent {
				if p == a {
					return true
				}
				seen[p] = true
			}
		}
		return false
	}
	twins := map[string]bool{}
	for step := 0; step < 2 && len(frontier) > 0; step++ {
		var next []string
		for _, q := range changed {
			if root[q] != "" {
				continue
			}
			for _, a := range frontier {
				if hangs(q, a) || hangs(a, q) || vmcStTouch(cur[q], cur[a], units, scale) {
					root[q] = root[a]
					next = append(next, q)
					break
				}
			}
			if root[q] != "" || step > 0 {
				continue
			}
			// Not touching the asked part: its twin, made to match it (the frontier is the asked parts).
			for _, a := range frontier {
				if vmcStTwinFor(q, a, own, prev, cur, backdrop, units, scale, shifted) {
					root[q] = a
					twins[q] = true
					next = append(next, q)
					break
				}
			}
		}
		frontier = next
	}
	out := map[string]string{}
	for q, a := range root {
		if q != a {
			out[q] = a
		}
	}
	return out, twins
}

// vmcStTwinFor says whether part q is asked part a's twin and made the same change as it this round, as a model
// makes a pair match ("lowered both handrails to match"): its name is a's but for a side, an end or a number
// (vmcStTwinStem: Handrail_Front and Handrail_Rear, Track_L and Track_R, Ladder_Step1 and Ladder_Step2), and its
// own changes are a's by the same amounts (vmcStSameChange). Never when the whole subject moved together
// (shifted), nor when more than two parts, and half the subject's or more, made that same change (vmcStManySame):
// that's a group changed as one, which a request about one of them didn't ask for. A part of another name that
// happens to change as much isn't one, and a page's landmarks aren't twins (their names are where they are).
func vmcStTwinFor(q, a string, own map[string][]VMCChange, prev, cur map[string]VMCPart, backdrop map[string]bool, units string, scale float64, shifted bool) bool {
	if units == "px" || shifted || backdrop[q] || backdrop[a] {
		return false
	}
	stem := vmcStTwinStem(q)
	if stem == "" || q == a || stem != vmcStTwinStem(a) {
		return false
	}
	return vmcStSameChange(q, a, own, prev, cur, scale) && !vmcStManySame(a, own, prev, cur, backdrop, scale)
}

// vmcStSideWords are the words a part's name says which of a pair or a row it is with: its side, its end, its
// level.
var vmcStSideWords = map[string]bool{
	"left": true, "right": true, "l": true, "r": true, "lh": true, "rh": true, "port": true, "starboard": true,
	"front": true, "rear": true, "back": true, "fore": true, "aft": true,
	"top": true, "bottom": true, "upper": true, "lower": true, "middle": true, "mid": true, "center": true, "centre": true,
	"inner": true, "outer": true, "fl": true, "fr": true, "rl": true, "rr": true, "lf": true, "rf": true, "lr": true,
}

// vmcStTwinStem is a part's name less what says which of a pair or a row it is: its side, end and level words
// (vmcStSideWords) and its numbers, in lower case. Handrail_Front and Handrail_Rear are both "handrail",
// Track_L and TrackRight "track", Cab_Window_R "cab_window", Ladder_Step2 and Ladder_Step.001 "ladder_step".
// "" when nothing is left ("Left", "001").
func vmcStTwinStem(name string) string {
	var words []string
	var cur []rune
	flush := func() {
		w := strings.ToLower(strings.TrimRightFunc(string(cur), unicode.IsDigit))
		cur = cur[:0]
		if w != "" && !vmcStSideWords[w] {
			words = append(words, w)
		}
	}
	rs := []rune(name)
	for i, r := range rs {
		switch {
		case !unicode.IsLetter(r) && !unicode.IsDigit(r):
			flush()
		case unicode.IsUpper(r) && i > 0 && unicode.IsLower(rs[i-1]):
			flush()
			cur = append(cur, r)
		default:
			cur = append(cur, r)
		}
	}
	flush()
	return strings.Join(words, "_")
}

// vmcStOwnKinds are the kinds of a part's own changes this round, a rename and going out of a view aside.
func vmcStOwnKinds(cs []VMCChange) map[string]bool {
	out := map[string]bool{}
	for _, c := range cs {
		if c.Kind != "renamed" && c.Kind != "out" {
			out[c.Kind] = true
		}
	}
	return out
}

// vmcStSameChange says whether parts q and a made the same change this round: the same kinds of change of their
// own (a rename aside) and nothing else, each by the same amount. Moved: their boxes' middles went the same way
// as far, within a move's tolerance. Resized: their sizes changed as much along each of their own axes. Turned:
// by the same turn. Reshaped: to the same counts of faces and vertices from the same. Mirrored the same way;
// repainted to the same materials; modifiers made the same; hidden or shown alike.
func vmcStSameChange(q, a string, own map[string][]VMCChange, prev, cur map[string]VMCPart, scale float64) bool {
	kq, ka := vmcStOwnKinds(own[q]), vmcStOwnKinds(own[a])
	if len(kq) == 0 || len(kq) != len(ka) {
		return false
	}
	bq, ok1 := prev[q]
	nq, ok2 := cur[q]
	ba, ok3 := prev[a]
	na, ok4 := cur[a]
	if !ok1 || !ok2 || !ok3 || !ok4 {
		return false
	}
	sizes := func(p VMCPart) [3]float64 {
		if p.Dims != ([3]float64{}) {
			return p.Dims
		}
		return vmcCmpBoxDims(p)
	}
	words := func(cs []VMCChange, kind string) string {
		for _, c := range cs {
			if c.Kind == kind {
				return c.Words
			}
		}
		return ""
	}
	for kind := range kq {
		if !ka[kind] {
			return false
		}
		switch kind {
		case "moved":
			tol := math.Max(vmcMoveTol(scale, bq, nq), vmcMoveTol(scale, ba, na))
			if vmcStDist(vmcStSub(vmcStPlace(nq), vmcStPlace(bq)), vmcStSub(vmcStPlace(na), vmcStPlace(ba))) > tol {
				return false
			}
		case "resized":
			sbq, snq, sba, sna := sizes(bq), sizes(nq), sizes(ba), sizes(na)
			for i := 0; i < 3; i++ {
				tol := math.Max(vmcPartSizeMin, vmcPartSizeFrac*math.Max(math.Abs(snq[i]), math.Abs(sna[i])))
				if math.Abs((snq[i]-sbq[i])-(sna[i]-sba[i])) > tol {
					return false
				}
			}
		case "turned":
			tq := vmcCmpQuatMul(vmcCmpQuatUnit(nq.Rot), vmcCmpQuatConj(vmcCmpQuatUnit(bq.Rot)))
			ta := vmcCmpQuatMul(vmcCmpQuatUnit(na.Rot), vmcCmpQuatConj(vmcCmpQuatUnit(ba.Rot)))
			if vmcAngleBetween(tq, ta) > vmcPartTurnMin {
				return false
			}
		case "reshaped":
			if bq.Faces != ba.Faces || nq.Faces != na.Faces || bq.Verts != ba.Verts || nq.Verts != na.Verts {
				return false
			}
		case "mirrored":
			if words(own[q], kind) != words(own[a], kind) {
				return false
			}
		case "repainted":
			if !slices.Equal(nq.Mats, na.Mats) || nq.MatHash != na.MatHash {
				return false
			}
		case "modifiers":
			if nq.ModHash != na.ModHash {
				return false
			}
		case "hidden", "shown":
		default:
			return false
		}
	}
	return true
}

// vmcStManySame says whether asked part a's change this round was made to many of the subject's parts: more
// than two of the parts that render in both rounds (backdrops left out), and half of them or more, a made it
// too. Then they changed as a group, not one to match another.
func vmcStManySame(a string, own map[string][]VMCChange, prev, cur map[string]VMCPart, backdrop map[string]bool, scale float64) bool {
	same, all := 0, 0
	for _, name := range vmcStSortedKeys(cur) {
		b, ok := prev[name]
		if !ok || backdrop[name] || !b.Render || !cur[name].Render {
			continue
		}
		all++
		if name == a || vmcStSameChange(name, a, own, prev, cur, scale) {
			same++
		}
	}
	return same > 2 && 2*same >= all
}

// vmcStChangedOtherThanMoved says whether a part's own changes hold more than a move (and a rename).
func vmcStChangedOtherThanMoved(cs []VMCChange) bool {
	return slices.ContainsFunc(cs, func(c VMCChange) bool { return c.Kind != "moved" && c.Kind != "renamed" })
}

// vmcStCommonShift is the move every part of the subject made together this round, if they all made one: the
// middle of each one's box moved the same, by more than a move's tolerance (a turn or a change of size about
// its middle doesn't count against it). Backdrops are left out; at least two parts.
func vmcStCommonShift(prev, cur map[string]VMCPart, backdrop map[string]bool, scale float64) ([3]float64, bool) {
	var d [3]float64
	n := 0
	tol := vmcMoveTol(scale)
	for _, name := range vmcStSortedKeys(cur) {
		a, ok := prev[name]
		b := cur[name]
		if !ok || backdrop[name] || !a.Render || !b.Render || !vmcCmpHasBox(a) || !vmcCmpHasBox(b) {
			continue
		}
		m := vmcStSub(vmcStBoxMid(b.Box), vmcStBoxMid(a.Box))
		if n > 0 && vmcStDist(m, d) > tol {
			return [3]float64{}, false
		}
		if n == 0 {
			d = m
		}
		n++
	}
	return d, n >= 2 && vmcStDist(d, [3]float64{}) > tol
}

// vmcStTouch says whether two parts' boxes touch: in a scene, within a hundredth of its size (or 5 mm); on a
// page, overlapping (one holds the other, or they cover each other: landmarks merely stacked one after
// another don't count).
func vmcStTouch(a, b VMCPart, units string, scale float64) bool {
	if !vmcCmpHasBox(a) || !vmcCmpHasBox(b) {
		return false
	}
	if units == "px" {
		return min(a.Box[1][0], b.Box[1][0]) > max(a.Box[0][0], b.Box[0][0]) &&
			min(a.Box[1][1], b.Box[1][1]) > max(a.Box[0][1], b.Box[0][1])
	}
	return vmcCmpBoxGap(a.Box, b.Box) <= math.Max(0.005, 0.01*scale)
}

// vmcStShapeOf is a settled state p with now's place, turn, size and shape: what a coupled change may change.
func vmcStShapeOf(p, now VMCPart) VMCPart {
	p.Loc, p.Rot, p.Scale, p.Box, p.Dims = now.Loc, now.Rot, now.Scale, now.Box, now.Dims
	p.Verts, p.Faces, p.Geo, p.ModHash = now.Verts, now.Faces, now.Geo, now.ModHash
	return p
}

// check: every settlement against this round. A broken one goes in round.Broken (and stays broken in the
// rounds after, until it's put back); one put back holds again.
func (st *vmcSettling) check() {
	for i := range st.s.Settled {
		se := &st.s.Settled[i]
		holds, change, back := vmcCheckSettled(*se, st.cur, st.scale, st.units)
		if holds {
			if se.State == "broken" {
				if se.Key != "" {
					st.note("%s's %s holds again: it's back within what was settled in round %d.", se.Part, vmcStValueName(se.Key), se.Since)
				} else {
					st.note("%s holds again: it's back as it was settled in round %d.", se.Part, se.Since)
				}
			}
			se.State, se.BrokenIn = "holds", 0
			continue
		}
		if se.State != "broken" {
			se.BrokenIn = st.round.N
		}
		se.State = "broken"
		st.round.Broken = append(st.round.Broken, VMCBroken{Part: se.Part, Since: se.Since, Request: se.Request, Change: change, Back: back,
			Key: se.Key, By: se.By, Near: st.nearAsked(se.Part)})
		if se.By == "hand" && st.asked[se.Part] && st.changed(se.Part) {
			st.note("%s was named in this round's request, but it was settled by hand (round %d), so the request didn't free it: unsettle it by hand to change it.", se.Part, se.Since)
		}
		if st.kept[se.Part] && se.Key == "" {
			// Kept words don't free it: "don't touch the boom" after the boom broke means the settled boom.
			st.note("This round's request speaks of %s as fine or to be kept, but it no longer matches how it was settled in round %d, so it stays settled as it was then. To keep it as it is now, unsettle it or settle it again by hand.", se.Part, se.Since)
		}
	}
}

// askedThisRound: a request still open from an earlier round stays open while it's asked about again or
// nothing else is; a request that names no part ("do it") makes its part's change the fix. It's withdrawn
// when the words keep the part ("the counterweight is fine"), and let go when the person asks about other
// parts: they've moved on, and a part named in passing ("make the arm as long as the boom") mustn't wait,
// round after round, for a change to call its fix. A part changed by a round that didn't ask for it is never
// its fix. Each part this round's request names that changed is this round's candidate, and one that didn't
// is open.
func (st *vmcSettling) askedThisRound() {
	var keep []VMCCandidate
	for _, c := range st.s.Candidates {
		switch {
		case vmcCandidateIsFix(c):
			keep = append(keep, c)
		case st.asked[c.Part]:
			// Asked again: it's this round's now.
		case st.kept[c.Part]:
			// "The counterweight is fine": the request is withdrawn.
		case st.request == vmcReqNoPart && st.changed(c.Part):
			keep = append(keep, VMCCandidate{Part: c.Part, Round: st.round.N, Request: c.Request, Before: st.before(c.Part), After: st.now(c.Part)})
			st.note("%s changed, which round %d asked for%s: it settles if the next request doesn't name it.", c.Part, c.Round, vmcStQuoted(c.Request))
		case st.request == vmcReqParts || st.changed(c.Part):
			// Moved on, or changed unasked: no longer open, and the change (said as not asked) isn't a fix.
		default:
			keep = append(keep, c)
			st.stillOpen = append(st.stillOpen, c)
		}
	}
	st.s.Candidates = keep

	for _, p := range st.round.Asked.Parts {
		if now, ok := st.renamed[p]; ok {
			p = now
		}
		if st.done[p] {
			continue
		}
		st.done[p] = true
		if se, ok := st.byHand(p); ok {
			if !st.changed(p) {
				st.openLine(p, fmt.Sprintf("asked in round %d%s, not changed; it was settled by hand in round %d, so it stays as it is until it's unsettled",
					st.round.N, vmcStQuoted(st.requestFor(p)), se.Since))
			}
			continue
		}
		if len(st.own[p]) > 0 { // any change but moving with another; added and renamed count
			st.addCandidate(VMCCandidate{Part: p, Round: st.round.N, Request: st.requestFor(p), Before: st.before(p), After: st.now(p)})
			continue
		}
		ask := VMCCandidate{Part: p, Round: st.round.N, Request: st.requestFor(p), Before: st.now(p)}
		st.addCandidate(ask)
		if with := st.with[p]; with != "" {
			st.openLine(p, fmt.Sprintf("asked in round %d%s, only moved with %s", st.round.N, vmcStQuoted(ask.Request), with))
		} else {
			st.openLine(p, vmcStOpenWords(st.cur, ask))
		}
	}
}

// finish: round.Open (this round's lines, then the requests still open from earlier rounds, oldest first),
// and each change of a settled part marked with the round it settled in.
func (st *vmcSettling) finish() {
	sort.SliceStable(st.stillOpen, func(i, j int) bool { return st.stillOpen[i].Round < st.stillOpen[j].Round })
	for _, c := range st.stillOpen {
		st.openLine(c.Part, vmcStOpenWords(st.cur, c))
	}
	st.round.Open = st.open

	since := map[string]int{}
	part := map[string]bool{} // the part has a settlement of the part itself (not a value): its round wins
	for _, se := range st.s.Settled {
		v, ok := since[se.Part]
		switch {
		case !ok, se.Key == "" && !part[se.Part], se.Key != "" && !part[se.Part] && se.Since < v:
			since[se.Part] = se.Since
		}
		if se.Key == "" {
			part[se.Part] = true
		}
	}
	for i := range st.round.Changes {
		c := &st.round.Changes[i]
		if v, ok := since[c.Part]; ok && c.Followed == "" {
			c.Settled = v
		}
	}
}

func (st *vmcSettling) openLine(part, words string) {
	line := part + ": " + words
	for _, l := range st.open {
		if strings.HasPrefix(l, part+": ") {
			return
		}
	}
	st.open = append(st.open, line)
}

// addCandidate keeps a candidate in place of any other for its part.
func (st *vmcSettling) addCandidate(c VMCCandidate) {
	st.s.Candidates = slices.DeleteFunc(st.s.Candidates, func(o VMCCandidate) bool { return o.Part == c.Part })
	st.s.Candidates = append(st.s.Candidates, c)
}

// requestFor is the request a part's fix answers, as kept with it: the person's words (the sentence that
// names the part when they're long, on one line), "your markup" when the markup named it.
func (st *vmcSettling) requestFor(part string) string {
	a := st.round.Asked
	markup := len(a.Markup) > 0 || a.By == "markup"
	words := strings.TrimSpace(a.Words)
	if words == "" {
		if markup {
			return "your markup"
		}
		return "asked by name"
	}
	if s := vmcStRequestNaming(words, part); s != "" {
		return s
	}
	if markup {
		if len([]rune(vmcStOneLine(words))) <= vmcRequestMax {
			return vmcStOneLine(words) + " (and your markup)"
		}
		return "your markup"
	}
	return vmcStCut(words, vmcRequestMax)
}

// vmcStOpenWords says why a request is still open (its part hasn't changed, or isn't there yet), with the
// request's words: a part can be named in praise or in passing, and the words tell a model which.
func vmcStOpenWords(cur map[string]VMCPart, ask VMCCandidate) string {
	if _, ok := cur[ask.Part]; !ok {
		return fmt.Sprintf("asked in round %d%s, not there yet", ask.Round, vmcStQuoted(ask.Request))
	}
	return fmt.Sprintf("asked in round %d%s, not changed yet", ask.Round, vmcStQuoted(ask.Request))
}

// vmcStQuoted is a request as an open line ends with it: its words quoted, short, plain ASCII quotes.
func vmcStQuoted(request string) string {
	switch request {
	case "", "asked by name":
		return ""
	case "your markup":
		return " (your markup)"
	}
	return ` ("` + strings.ReplaceAll(vmcStCut(request, 80), `"`, "'") + `")`
}

// vmcCandidateIsFix says whether a candidate is a fix waiting to be accepted (it changed on request) rather
// than a request still open (asked about, not changed yet: no After). The chat's screens show only fixes as
// candidates.
func vmcCandidateIsFix(c VMCCandidate) bool { return c.After.Name != "" }

// ---------- checking a settlement ----------

// vmcCheckSettled checks a settlement against the parts now: whether it holds, and when it doesn't, what
// changed in words (to follow the part's name: "turned 180° about Z") and whether that's back toward the
// state the person rejected.
func vmcCheckSettled(se VMCSettled, parts map[string]VMCPart, scale float64, units string) (holds bool, change string, back bool) {
	p, present := parts[se.Part]
	if se.Key != "" {
		if !present {
			return false, "removed", false
		}
		v, ok := vmcSettledValue(p, se.Key)
		if !ok {
			return true, "", false // a key this Chimera can't read (a settled.json from elsewhere): nothing to judge
		}
		tol := math.Max(se.Tol, vmcSettleFloor(se.Key, units))
		d := v - se.Want
		if strings.HasPrefix(se.Key, "angle.") {
			d = vmcStWrapDegrees(d)
		}
		if math.Abs(d) <= tol*(1+1e-9)+1e-12 {
			return true, "", false
		}
		if se.Rejected != nil && !vmcSettleAbsent(*se.Rejected) {
			r, _ := vmcSettledValue(*se.Rejected, se.Key)
			dr := v - r
			if strings.HasPrefix(se.Key, "angle.") {
				dr = vmcStWrapDegrees(dr)
			}
			back = math.Abs(dr) < math.Abs(d)
		}
		return false, vmcStValueWords(se.Key, v, se.Want, tol, units), back
	}
	if vmcSettleAbsent(se.Settled) {
		// Settled as removed: it holds while it isn't there, or doesn't render.
		if !present || !p.Render {
			return true, "", false
		}
		return false, fmt.Sprintf("back after it was removed in round %d", se.Since), true
	}
	if !present {
		return false, "removed", se.Rejected != nil && vmcSettleAbsent(*se.Rejected)
	}
	changes := vmcPartChanges(se.Settled, p, scale, units)
	if len(changes) == 0 {
		return true, "", false
	}
	if se.Rejected != nil {
		back = vmcBackToRejected(se.Settled, *se.Rejected, p, changes, scale, units)
	}
	return false, vmcStJoinChanges(changes), back
}

// vmcBackToRejected says whether a part that broke its settlement is now closer to the state the person
// rejected than to the one they settled, in what changed: of the ways it changed that the fix had changed
// too (place, size, angle, and shape, paint, modifiers, being shown, style and text, which are back only
// when they're as they were rejected), the one that moved furthest compared with the fix decides.
func vmcBackToRejected(settled, rejected, now VMCPart, breaks []VMCChange, scale float64, units string) bool {
	if vmcSettleAbsent(rejected) {
		return false // the fix added it, and it's here (a part gone is "removed")
	}
	fixed := map[string]bool{}
	for _, c := range vmcPartChanges(rejected, settled, scale, units) {
		fixed[c.Kind] = true
	}
	back, most := false, -1.0
	for _, c := range breaks {
		if !fixed[c.Kind] {
			continue
		}
		if ratio, b, ok := vmcStBackIn(c.Kind, settled, rejected, now); ok && ratio > most {
			back, most = b, ratio
		}
	}
	return back
}

// vmcStBackIn compares a part now with its settled and rejected states in one way it changed: how far it
// went compared with the fix, and whether it's closer to the rejected state.
func vmcStBackIn(kind string, settled, rejected, now VMCPart) (ratio float64, back, ok bool) {
	measure := func(ds, dr, fix float64) (float64, bool, bool) {
		if fix <= 1e-12 {
			return 0, false, false
		}
		return ds / fix, dr < ds, true
	}
	switch kind {
	case "moved":
		s, r, n := vmcStPlace(settled), vmcStPlace(rejected), vmcStPlace(now)
		return measure(vmcStDist(n, s), vmcStDist(n, r), vmcStDist(s, r))
	case "turned":
		return measure(vmcAngleBetween(now.Rot, settled.Rot), vmcAngleBetween(now.Rot, rejected.Rot), vmcAngleBetween(settled.Rot, rejected.Rot))
	case "resized":
		return measure(vmcStDist(now.Dims, settled.Dims), vmcStDist(now.Dims, rejected.Dims), vmcStDist(settled.Dims, rejected.Dims))
	case "reshaped":
		return 1, now.Geo == rejected.Geo, true
	case "repainted":
		return 1, now.MatHash == rejected.MatHash && slices.Equal(now.Mats, rejected.Mats), true
	case "modifiers":
		return 1, now.ModHash == rejected.ModHash, true
	case "hidden", "shown":
		return 1, now.Render == rejected.Render, true
	case "restyled":
		return 1, now.Font == rejected.Font && now.Color == rejected.Color && now.Bg == rejected.Bg, true
	case "retexted":
		return 1, now.TextHash == rejected.TextHash, true
	}
	return 0, false, false
}

// vmcStJoinChanges says a part's changes in words, each starting with its verb so the whole reads after the
// part's name: "moved 0.12 m along +X and turned 180° about Z", "resized: X size 2.60 to 2.90 m".
func vmcStJoinChanges(changes []VMCChange) string {
	var words []string
	for _, c := range changes {
		words = append(words, strings.TrimSpace(vmcChangePhrase("", c.Kind, c.Words)))
	}
	if len(words) > 3 {
		words = append(words[:3], fmt.Sprintf("%d more changes", len(words)-3))
	}
	switch len(words) {
	case 0:
		return "changed"
	case 1:
		return words[0]
	}
	return strings.Join(words[:len(words)-1], ", ") + " and " + words[len(words)-1]
}

// vmcSettleAbsent says whether a state kept for a part is "not there": a part removed (or not yet added) is
// kept as an empty part with only its name.
func vmcSettleAbsent(p VMCPart) bool {
	return p.Name != "" && p.Type == "" && !p.Render && p.Box == [2][3]float64{} && p.Dims == [3]float64{} &&
		p.Verts == 0 && p.Faces == 0 && p.Geo == ""
}

// ---------- values kept by hand ----------

// vmcSettledValue is a part's value for a key of vmcSettleKeys.
func vmcSettledValue(p VMCPart, key string) (float64, bool) {
	f := strings.Split(key, ".")
	if len(f) < 2 {
		return 0, false
	}
	axis := strings.Index("xyz", f[len(f)-1])
	if axis < 0 || len(f[len(f)-1]) != 1 {
		return 0, false
	}
	switch {
	case len(f) == 2 && f[0] == "dims":
		return p.Dims[axis], true
	case len(f) == 2 && f[0] == "loc":
		return p.Loc[axis], true
	case len(f) == 2 && f[0] == "angle":
		return vmcStQuat(p.Rot).euler()[axis], true
	case len(f) == 3 && f[0] == "box" && f[1] == "min":
		return p.Box[0][axis], true
	case len(f) == 3 && f[0] == "box" && f[1] == "max":
		return p.Box[1][axis], true
	}
	return 0, false
}

// vmcSettleFloor is the least tolerance a value is checked with: a measuring's noise.
func vmcSettleFloor(key, units string) float64 {
	switch {
	case strings.HasPrefix(key, "angle."):
		return vmcSettleFloorDeg
	case units == "px":
		return vmcSettleFloorPx
	}
	return vmcSettleFloorM
}

// vmcStValueName is a value's name in words: "X size", "lowest Z", "Z angle".
func vmcStValueName(key string) string {
	f := strings.Split(key, ".")
	axis := strings.ToUpper(f[len(f)-1])
	switch {
	case f[0] == "dims":
		return axis + " size"
	case f[0] == "loc":
		return axis + " position"
	case f[0] == "angle":
		return axis + " angle"
	case len(f) == 3 && f[0] == "box" && f[1] == "min":
		return "lowest " + axis
	case len(f) == 3 && f[0] == "box" && f[1] == "max":
		return "highest " + axis
	}
	return key
}

// vmcStValueWords says a value that's out of its tolerance: "X size now 2.71 m (settled at 2.60 m, within
// 0.02 m)".
func vmcStValueWords(key string, v, want, tol float64, units string) string {
	f := strings.Split(key, ".")
	name := vmcStValueName(key)
	say := func(x float64) string {
		switch {
		case f[0] == "angle":
			return fmt.Sprintf("%.1f°", x)
		case units == "px":
			if tol < 1 {
				return fmt.Sprintf("%.1f px", x)
			}
			return fmt.Sprintf("%.0f px", x)
		case tol < 0.001:
			return fmt.Sprintf("%.4f m", x)
		case tol < 0.01:
			return fmt.Sprintf("%.3f m", x)
		}
		return fmt.Sprintf("%.2f m", x)
	}
	return fmt.Sprintf("%s now %s (settled at %s, within %s)", name, say(v), say(want), say(tol))
}

// vmcStWrapDegrees is an angle's difference between -180 and 180 degrees.
func vmcStWrapDegrees(d float64) float64 {
	d = math.Mod(d+180, 360)
	if d < 0 {
		d += 360
	}
	return d - 180
}

// ---------- settling by hand ----------

// vmcSettleHand settles part by hand at round n, the newest round the ratchet kept, whose facts are cur: with
// key empty the part as it is (settling it again replaces its settlement; the rejected state of the one it
// replaces is kept, so going back to it still says so), else a value with its tolerance ("dims.x" wanting
// want, within tol: one that doesn't hold now is settled broken, the person's number to meet). why is the
// person's words. Either way the person decided: the settlement is approved (never one settled by their
// silence), and a request about it still open, or a fix of it waiting, is dropped (for a value, only the open
// request: a fix can still settle the rest of the part). Settling by hand a part settled by silence, as it is,
// is how the person approves it.
func vmcSettleHand(s *VMCSettledFile, part string, n int, cur VMCFacts, key string, want, tol float64, why string) error {
	part, key, why = strings.TrimSpace(part), strings.ToLower(strings.TrimSpace(key)), strings.TrimSpace(why)
	if part == "" {
		return errors.New("give the part to settle")
	}
	for _, v := range []float64{want, tol} {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return fmt.Errorf("%v isn't a number a settlement can keep", v)
		}
	}
	if tol < 0 {
		return fmt.Errorf("a tolerance can't be below 0 (%g)", tol)
	}
	parts := vmcStParts(cur.Parts)
	p, ok := parts[part]
	if !ok {
		return fmt.Errorf("there's no part called %q in round %d%s", part, n, vmcStNamesLike(part, vmcStPartNames(cur.Parts)))
	}
	if why == "" {
		why = "settled by hand"
	}
	if key == "" {
		if want != 0 || tol != 0 {
			return errors.New("a wanted value and a tolerance need a key to keep them in, such as dims.x")
		}
		var rejected *VMCPart
		s.Settled = slices.DeleteFunc(s.Settled, func(se VMCSettled) bool {
			if se.Part != part || se.Key != "" {
				return false
			}
			if se.Rejected != nil && rejected == nil {
				r := *se.Rejected
				rejected = &r
			}
			return true
		})
		s.Settled = append(s.Settled, VMCSettled{Part: part, Since: n, Request: why, Settled: p, Rejected: rejected, By: "hand", State: "holds"})
		s.Candidates = slices.DeleteFunc(s.Candidates, func(c VMCCandidate) bool { return c.Part == part })
		return nil
	}
	if !slices.Contains(vmcSettleKeys, key) {
		return fmt.Errorf("there's no value called %q to keep: it's one of %s", key, strings.Join(vmcSettleKeys, ", "))
	}
	units := cur.Units
	if units == "" {
		units = "m"
	}
	se := VMCSettled{Part: part, Key: key, Want: want, Tol: tol, Since: n, Request: why, Settled: p, By: "hand", State: "holds"}
	if holds, _, _ := vmcCheckSettled(se, parts, vmcSceneScale(cur), units); !holds {
		se.State, se.BrokenIn = "broken", n
	}
	s.Settled = slices.DeleteFunc(s.Settled, func(o VMCSettled) bool { return o.Part == part && o.Key == key })
	s.Settled = append(s.Settled, se)
	s.Candidates = slices.DeleteFunc(s.Candidates, func(c VMCCandidate) bool { return c.Part == part && !vmcCandidateIsFix(c) })
	return nil
}

// vmcUnsettleHand takes part's settlements away (by hand or accepted, the part and its values), and any fix
// of it waiting to be accepted or request about it still open: it's free to change again.
func vmcUnsettleHand(s *VMCSettledFile, part string) error {
	part = strings.TrimSpace(part)
	if part == "" {
		return errors.New("give the part to unsettle")
	}
	had := len(s.Settled) + len(s.Candidates)
	s.Settled = slices.DeleteFunc(s.Settled, func(se VMCSettled) bool { return se.Part == part })
	s.Candidates = slices.DeleteFunc(s.Candidates, func(c VMCCandidate) bool { return c.Part == part })
	if len(s.Settled)+len(s.Candidates) == had {
		var names []string
		for _, se := range s.Settled {
			names = vmcAddName(names, se.Part)
		}
		return fmt.Errorf("%s isn't settled%s", part, vmcStNamesLike(part, names))
	}
	return nil
}

// vmcStNamesLike suggests names close to one that wasn't found: the one differing only in case, else those
// that hold it, else all of them when there are few.
func vmcStNamesLike(name string, names []string) string {
	if len(names) == 0 {
		return ""
	}
	for _, n := range names {
		if strings.EqualFold(n, name) {
			return fmt.Sprintf(" (did you mean %s?)", n)
		}
	}
	var like []string
	for _, n := range names {
		if strings.Contains(strings.ToLower(n), strings.ToLower(name)) || strings.Contains(strings.ToLower(name), strings.ToLower(n)) {
			like = append(like, n)
		}
	}
	if len(like) == 0 && len(names) <= 8 {
		like = names
	}
	if len(like) == 0 {
		return ""
	}
	if len(like) > 8 {
		like = append(like[:8:8], "…")
	}
	return " (" + strings.Join(like, ", ") + ")"
}

// ---------- the ratchet ----------

// vmcRatchet marks cur Rejected when it goes backwards: it broke a settlement, or its mean score is more than
// vmcRatchetSlack below the best round's over the views both were scored on against the same target
// (vmcSharedViews: a target pinned for another view, or a harder photo for this one, compares nothing). Best
// when it's the best round now. rounds are every finished round before it, in order, rejected ones included;
// their flags are left as they were (vmcBestRound works the best out again from all of them).
func vmcRatchet(rounds []VMCRound, cur *VMCRound) {
	cur.Rejected, cur.Best = false, false
	// Only the breaks this round made (a part it changed itself): one that stood from before (a value settled by
	// hand that doesn't hold yet) isn't its doing. A break near a part it asked about (the asked change may have
	// needed it) is kept when the round scores better than the best round; one with nothing asked near it never.
	var plain, near []string
	spaces, parts := 0, 0
	for _, b := range cur.Broken {
		if !vmcBrokenFresh(*cur, b) {
			continue
		}
		name := b.Part
		if b.Empty != "" {
			name = fmt.Sprintf("the space kept empty %q", b.Empty) // filled: never kept
			spaces++
		} else {
			parts++
		}
		if b.Near == "" {
			plain = vmcAddName(plain, name)
		} else {
			near = vmcAddName(near, name)
		}
	}
	better := false
	if len(near) > 0 && len(plain) == 0 {
		if bn := vmcBestRound(rounds); bn >= 0 {
			for _, r := range rounds {
				if views := vmcSharedViews(*cur, r); r.N == bn && len(views) > 0 && vmcMeanOver(cur.Score, views) > vmcMeanOver(r.Score, views)+1e-9 {
					better = true
				}
			}
		}
	}
	if broke := append(plain, near...); len(plain) > 0 || len(near) > 0 && !better {
		cur.Rejected = true
		what := "a settled part"
		switch {
		case spaces > 0 && parts == 0:
			cur.Notes = append(cur.Notes, fmt.Sprintf("Not kept by the ratchet: it filled %s.", vmcAndList(broke, 6)))
			return
		case spaces > 0:
			what = "what was settled"
		case len(broke) > 1:
			what = "settled parts"
		}
		cur.Notes = append(cur.Notes, fmt.Sprintf("Not kept by the ratchet: it broke %s (%s).", what, strings.Join(broke, ", ")))
		return
	}
	if _, ok := vmcRatchetMean(cur.Score); ok {
		if bn := vmcBestRound(rounds); bn >= 0 {
			for _, r := range rounds {
				if r.N != bn {
					continue
				}
				views := vmcSharedViews(*cur, r)
				if len(views) == 0 {
					break // scored on other views, or against another target: nothing to go backwards from
				}
				mean, best := vmcMeanOver(cur.Score, views), vmcMeanOver(r.Score, views)
				if best-mean > vmcRatchetSlack+1e-9 {
					cur.Rejected = true
					cur.Notes = append(cur.Notes, fmt.Sprintf("Not kept by the ratchet: it scores %.3f, more than %.2f below round %d's %.3f%s.",
						mean, vmcRatchetSlack, bn, best, vmcOverViews(views, cur.Score, r.Score)))
					return
				}
			}
		}
	}
	cur.Best = vmcBestRound(append(slices.Clip(rounds), *cur)) == cur.N
}

// vmcSharedViews are the views two rounds were both scored on against the same target, in order. A round from
// before the targets were recorded with its scores (ScoredWith) is taken to share its views' targets.
func vmcSharedViews(a, b VMCRound) []string {
	var out []string
	for v, x := range a.Score {
		y, ok := b.Score[v]
		if !ok || math.IsNaN(x) || math.IsInf(x, 0) || math.IsNaN(y) || math.IsInf(y, 0) {
			continue
		}
		if ta, tb := a.ScoredWith[v], b.ScoredWith[v]; ta != "" && tb != "" && ta != tb {
			continue
		}
		out = append(out, v)
	}
	sort.Strings(out)
	return out
}

// vmcMeanOver is a round's mean score over views.
func vmcMeanOver(score map[string]float64, views []string) float64 {
	if len(views) == 0 {
		return 0
	}
	sum := 0.0
	for _, v := range views {
		sum += score[v]
	}
	return sum / float64(len(views))
}

// vmcOverViews says which views a comparison of scores was over, when they aren't all a round has.
func vmcOverViews(views []string, a, b map[string]float64) string {
	if len(views) == len(a) && len(views) == len(b) {
		return ""
	}
	return " (over " + strings.Join(views, ", ") + ", the views both were scored on against the same target)"
}

// vmcBestRound is the number of the best of rounds (-1 when none can be): of the rounds that weren't rejected
// and broke no settlement, the one with the highest score (ties: the later one); with no scores among them,
// the latest. Rounds are weighed in order, each against the best so far over the views both were scored on
// against the same target (vmcSharedViews): one scored only on other views or against another target (a
// target pinned or replaced since) is the newer measure, and takes over. A round that broke a settlement is
// never the best, even when the ratchet was off and kept it: it's no state to go back to. The brief and a
// chat's ratchet call it.
func vmcBestRound(rounds []VMCRound) int {
	best, latest := -1, -1
	var bestR VMCRound
	for _, r := range rounds {
		// Not a round the ratchet put back, nor one with a break said plainly: one whose only breaks are near a
		// part it asked about (kept by the ratchet as it scored better) can be.
		if r.Rejected || slices.ContainsFunc(r.Broken, func(b VMCBroken) bool { return b.Near == "" }) {
			continue
		}
		latest = max(latest, r.N)
		if _, ok := vmcRatchetMean(r.Score); !ok {
			continue
		}
		views := vmcSharedViews(r, bestR)
		switch {
		case best < 0, len(views) == 0 && r.N > best:
			best, bestR = r.N, r
		case len(views) == 0:
		default:
			mine, theirs := vmcMeanOver(r.Score, views), vmcMeanOver(bestR.Score, views)
			if mine > theirs+1e-9 || mine >= theirs-1e-9 && r.N > best {
				best, bestR = r.N, r
			}
		}
	}
	if best >= 0 {
		return best
	}
	return latest
}

// vmcRatchetMean is the mean of a round's scores (false when it has none).
func vmcRatchetMean(score map[string]float64) (float64, bool) {
	views := make([]string, 0, len(score))
	for v, x := range score {
		if !math.IsNaN(x) && !math.IsInf(x, 0) {
			views = append(views, v)
		}
	}
	if len(views) == 0 {
		return 0, false
	}
	sort.Strings(views)
	sum := 0.0
	for _, v := range views {
		sum += score[v]
	}
	return sum / float64(len(views)), true
}

// ---------- renames ----------

// vmcStRenamedFrom is the name a part renamed this round had: from the change's words ("renamed from
// Boom_Body"), else a gone part's name the words hold, else the one gone part with the same shape.
func vmcStRenamedFrom(c VMCChange, prev, cur map[string]VMCPart) string {
	gone := func(name string) bool {
		_, was := prev[name]
		_, is := cur[name]
		return name != "" && was && !is
	}
	if i := strings.Index(c.Words, "from "); i >= 0 {
		rest := strings.TrimSpace(c.Words[i+len("from "):])
		for _, cut := range []string{"", " (", ",", ";"} {
			name := rest
			if cut != "" {
				if j := strings.Index(rest, cut); j >= 0 {
					name = rest[:j]
				}
			}
			name = strings.Trim(strings.TrimSpace(name), "\"'`“”‘’.,;:()")
			if gone(name) {
				return name
			}
		}
	}
	var named []string
	for _, name := range vmcStSortedKeys(prev) {
		if gone(name) && vmcStHasName(c.Words, name) {
			named = append(named, name)
		}
	}
	if len(named) == 1 {
		return named[0]
	}
	if p, ok := cur[c.Part]; ok && p.Geo != "" {
		var same []string
		for _, name := range vmcStSortedKeys(prev) {
			if gone(name) && prev[name].Geo == p.Geo {
				same = append(same, name)
			}
		}
		if len(same) == 1 {
			return same[0]
		}
	}
	return ""
}

func vmcStRenamedPart(p VMCPart, name string) VMCPart {
	if p.Name != "" {
		p.Name = name
	}
	return p
}

// vmcStHasName says whether words hold name as a whole word (part names hold _ . and digits).
func vmcStHasName(words, name string) bool {
	inName := func(r rune) bool { return r == '_' || r == '.' || unicode.IsLetter(r) || unicode.IsDigit(r) }
	for i := 0; i < len(words); {
		j := strings.Index(words[i:], name)
		if j < 0 {
			return false
		}
		j += i
		k := j + len(name)
		before, after := rune(' '), rune(' ')
		if j > 0 {
			before = []rune(words[:j])[len([]rune(words[:j]))-1]
		}
		if k < len(words) {
			after = []rune(words[k:])[0]
		}
		if !inName(before) && (!inName(after) || after == '.' && (k+1 == len(words) || words[k+1] == ' ')) {
			return true
		}
		i = j + 1
	}
	return false
}

// ---------- the request kept with a fix ----------

// vmcStRequestNaming is what of a request names part: the whole request (on one line) when it's short, else
// its sentence that names the part most, cut to vmcRequestMax; "" when it doesn't name the part.
func vmcStRequestNaming(words, part string) string {
	keys := vmcStNameWords(part)
	if len(keys) == 0 {
		return ""
	}
	if line := vmcStOneLine(words); len([]rune(line)) <= vmcRequestMax {
		if vmcStNamedIn(line, keys) > 0 {
			return line
		}
		return ""
	}
	best, most := "", 0
	for _, s := range vmcStSentences(words) {
		if n := vmcStNamedIn(s, keys); n > most {
			best, most = s, n
		}
	}
	if best == "" {
		return ""
	}
	return vmcStCut(best, vmcRequestMax)
}

// vmcStNameWords are a part name's words a person would use: "Boom_Body" boom and body, "TrackLeft" track and
// left, "Cab.Window.001" cab and window (numbers and one- or two-letter pieces dropped).
func vmcStNameWords(name string) []string {
	var words []string
	var cur []rune
	flush := func() {
		if len(cur) >= 3 {
			words = vmcAddName(words, strings.ToLower(string(cur)))
		}
		cur = cur[:0]
	}
	rs := []rune(name)
	for i, r := range rs {
		switch {
		case !unicode.IsLetter(r):
			flush()
		case unicode.IsUpper(r) && i > 0 && unicode.IsLower(rs[i-1]):
			flush()
			cur = append(cur, r)
		default:
			cur = append(cur, r)
		}
	}
	flush()
	return words
}

// vmcStNamedIn counts the name words a text holds as words (a plural or singular counts).
func vmcStNamedIn(text string, keys []string) int {
	seen := map[string]bool{}
	for _, w := range strings.FieldsFunc(strings.ToLower(text), func(r rune) bool { return !unicode.IsLetter(r) }) {
		for _, k := range keys {
			if w == k || w == k+"s" || w == k+"es" || k == w+"s" || k == w+"es" {
				seen[k] = true
			}
		}
	}
	return len(seen)
}

// vmcStSentences splits words into sentences: at line ends, and after . ! or ? followed by a space.
func vmcStSentences(words string) []string {
	var out []string
	var cur []rune
	rs := []rune(words)
	for i, r := range rs {
		if r == '\n' {
			out = append(out, string(cur))
			cur = cur[:0]
			continue
		}
		cur = append(cur, r)
		if (r == '.' || r == '!' || r == '?') && (i+1 == len(rs) || unicode.IsSpace(rs[i+1])) {
			out = append(out, string(cur))
			cur = cur[:0]
		}
	}
	out = append(out, string(cur))
	var kept []string
	for _, s := range out {
		if s = vmcStOneLine(s); s != "" {
			kept = append(kept, s)
		}
	}
	return kept
}

// vmcStOneLine is text with its spaces and line ends made single spaces.
func vmcStOneLine(text string) string { return strings.Join(strings.Fields(text), " ") }

// vmcStCut is text on one line, cut at a word to at most max characters with "..." (plain ASCII: the
// brief's words are).
func vmcStCut(text string, max int) string {
	rs := []rune(vmcStOneLine(text))
	if len(rs) <= max {
		return string(rs)
	}
	cut := rs[:max-3]
	if i := strings.LastIndexByte(string(cut), ' '); i > len(string(cut))*2/3 {
		cut = []rune(string(cut)[:i])
	}
	return strings.TrimRight(string(cut), " ,;:.-") + "..."
}

// ---------- moving the kept states with a parent ----------

// vmcStMovedWith moves a kept state p by the motion that took a part from `from` to `to`: turned about and
// moved with it, and (sizes) its size changed by as much. own: from and to are the kept part's own states,
// so its box goes with its box (exactly, for a state as it was in the base round); else they're its
// parent's, about whose origin it turns.
func vmcStMovedWith(p, from, to VMCPart, own, sizes bool) VMCPart {
	q := vmcStQuat(to.Rot).unit().mul(vmcStQuat(from.Rot).unit().conj())
	turned := vmcAngleBetween(from.Rot, to.Rot) > 1e-6
	if turned {
		p.Rot = q.mul(vmcStQuat(p.Rot).unit())
	} else {
		q = vmcStQuat{1, 0, 0, 0}
	}
	p.Loc = vmcStAdd(q.apply(vmcStSub(p.Loc, from.Loc)), to.Loc)
	if p.Box != ([2][3]float64{}) {
		mid, half := vmcStBoxMid(p.Box), vmcStBoxHalf(p.Box)
		pivot, moved := from.Loc, to.Loc
		if own {
			pivot, moved = vmcStPlace(from), vmcStPlace(to)
		}
		mid = vmcStAdd(q.apply(vmcStSub(mid, pivot)), moved)
		switch {
		case sizes && from.Box != ([2][3]float64{}) && to.Box != ([2][3]float64{}):
			fh, th := vmcStBoxHalf(from.Box), vmcStBoxHalf(to.Box)
			for i := range half {
				half[i] = math.Max(0, half[i]+th[i]-fh[i])
			}
		case turned:
			half = q.turnedHalf(half)
		}
		p.Box = [2][3]float64{vmcStSub(mid, half), vmcStAdd(mid, half)}
	}
	if sizes {
		for i := 0; i < 3; i++ {
			p.Dims[i] = math.Max(0, p.Dims[i]+to.Dims[i]-from.Dims[i])
			if from.Scale[i] != 0 {
				p.Scale[i] *= to.Scale[i] / from.Scale[i]
			}
		}
	}
	return p
}

// vmcStPlace is where a part is: its box's middle, or its location when it has no box.
func vmcStPlace(p VMCPart) [3]float64 {
	if p.Box == ([2][3]float64{}) {
		return p.Loc
	}
	return vmcStBoxMid(p.Box)
}

func vmcStBoxMid(b [2][3]float64) [3]float64 {
	return [3]float64{(b[0][0] + b[1][0]) / 2, (b[0][1] + b[1][1]) / 2, (b[0][2] + b[1][2]) / 2}
}

func vmcStBoxHalf(b [2][3]float64) [3]float64 {
	return [3]float64{math.Abs(b[1][0]-b[0][0]) / 2, math.Abs(b[1][1]-b[0][1]) / 2, math.Abs(b[1][2]-b[0][2]) / 2}
}

func vmcStAdd(a, b [3]float64) [3]float64 { return [3]float64{a[0] + b[0], a[1] + b[1], a[2] + b[2]} }
func vmcStSub(a, b [3]float64) [3]float64 { return [3]float64{a[0] - b[0], a[1] - b[1], a[2] - b[2]} }
func vmcStDist(a, b [3]float64) float64 {
	d := vmcStSub(a, b)
	return math.Sqrt(d[0]*d[0] + d[1]*d[1] + d[2]*d[2])
}

// vmcStQuat is an orientation, w x y z (as VMCPart.Rot).
type vmcStQuat [4]float64

// unit is q of length 1 (no turn when q is zero, as a page's landmarks are).
func (q vmcStQuat) unit() vmcStQuat {
	n := math.Sqrt(q[0]*q[0] + q[1]*q[1] + q[2]*q[2] + q[3]*q[3])
	if n < 1e-12 {
		return vmcStQuat{1, 0, 0, 0}
	}
	return vmcStQuat{q[0] / n, q[1] / n, q[2] / n, q[3] / n}
}

func (q vmcStQuat) conj() vmcStQuat { return vmcStQuat{q[0], -q[1], -q[2], -q[3]} }

// mul is the turn q after r (Hamilton's product q r).
func (q vmcStQuat) mul(r vmcStQuat) vmcStQuat {
	return vmcStQuat{
		q[0]*r[0] - q[1]*r[1] - q[2]*r[2] - q[3]*r[3],
		q[0]*r[1] + q[1]*r[0] + q[2]*r[3] - q[3]*r[2],
		q[0]*r[2] - q[1]*r[3] + q[2]*r[0] + q[3]*r[1],
		q[0]*r[3] + q[1]*r[2] - q[2]*r[1] + q[3]*r[0],
	}
}

// matrix is q's rotation, row by row, for column vectors.
func (q vmcStQuat) matrix() [3][3]float64 {
	u := q.unit()
	w, x, y, z := u[0], u[1], u[2], u[3]
	return [3][3]float64{
		{1 - 2*(y*y+z*z), 2 * (x*y - w*z), 2 * (x*z + w*y)},
		{2 * (x*y + w*z), 1 - 2*(x*x+z*z), 2 * (y*z - w*x)},
		{2 * (x*z - w*y), 2 * (y*z + w*x), 1 - 2*(x*x+y*y)},
	}
}

func (q vmcStQuat) apply(v [3]float64) [3]float64 {
	m := q.matrix()
	return [3]float64{
		m[0][0]*v[0] + m[0][1]*v[1] + m[0][2]*v[2],
		m[1][0]*v[0] + m[1][1]*v[1] + m[1][2]*v[2],
		m[2][0]*v[0] + m[2][1]*v[1] + m[2][2]*v[2],
	}
}

// turnedHalf is the half sizes of the box around a box of half sizes h turned by q.
func (q vmcStQuat) turnedHalf(h [3]float64) [3]float64 {
	m := q.matrix()
	var out [3]float64
	for i := 0; i < 3; i++ {
		out[i] = math.Abs(m[i][0])*h[0] + math.Abs(m[i][1])*h[1] + math.Abs(m[i][2])*h[2]
	}
	return out
}

// euler is q as Blender shows a world rotation (XYZ Euler, in degrees): of the two angle sets that make the
// same rotation, the one with the smaller angles, as Blender's to_euler() picks.
func (q vmcStQuat) euler() [3]float64 {
	m := q.matrix()
	cy := math.Hypot(m[0][0], m[1][0])
	var a, b [3]float64
	if cy > 16*1.1920929e-7 {
		a = [3]float64{math.Atan2(m[2][1], m[2][2]), math.Atan2(-m[2][0], cy), math.Atan2(m[1][0], m[0][0])}
		b = [3]float64{math.Atan2(-m[2][1], -m[2][2]), math.Atan2(-m[2][0], -cy), math.Atan2(-m[1][0], -m[0][0])}
	} else {
		a = [3]float64{math.Atan2(-m[1][2], m[1][1]), math.Atan2(-m[2][0], cy), 0}
		b = a
	}
	if math.Abs(a[0])+math.Abs(a[1])+math.Abs(a[2]) > math.Abs(b[0])+math.Abs(b[1])+math.Abs(b[2]) {
		a = b
	}
	for i := range a {
		a[i] *= 180 / math.Pi
	}
	return a
}

// ---------- small helpers ----------

func vmcStParts(parts []VMCPart) map[string]VMCPart {
	out := make(map[string]VMCPart, len(parts))
	for _, p := range parts {
		if _, ok := out[p.Name]; !ok && p.Name != "" {
			out[p.Name] = p
		}
	}
	return out
}

func vmcStPartNames(parts []VMCPart) []string {
	var out []string
	for _, p := range parts {
		out = vmcAddName(out, p.Name)
	}
	return out
}

func vmcStSortedKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
