package main

// The brief (docs/vmc-plan.md, section 4) and ledger.md, the history for a person, rebuilt by every snap
// and every chimera vmc brief (holding the ledger's lock).
//
// The brief is what a model actually gets of the visual memory, every round, the same shape whatever the
// round. Tonight's perception study (tests/vmc/perception/REPORT.md) decided it, over the plan where they
// differ: given Chimera's measured line every model named the part and the change every time, and from
// pictures alone the best did under half. So the words carry everything that matters, one change a line,
// each with the part's exact name, one plain verb and the amount with its direction or axis; a round where
// nothing changed says so and sends no picture (pictures of an unchanged machine drew invented changes,
// and even overrode "No part changed."); and the history is a line a round, not a filmstrip. The pictures
// (vmc_sheet.go) are only what helps a model that sees, fitted to its budget: a model that gets none, or
// only brief-2, still has the whole brief in the words.

import (
	"errors"
	"fmt"
	"image"
	"image/draw"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
)

const (
	vmcSettledMax   = 20 // settled parts listed, at most (then "and N more")
	vmcBrokenMax    = 5  // BROKEN lines, at most (then the rest named in one)
	vmcChangesMax   = 12 // change lines, at most (then the rest counted by kind)
	vmcHistoryMax   = 8  // rounds in the history, at most (older ones counted)
	vmcAskedChars   = 240
	vmcRequestChars = 44 // a request in the settled list
	vmcHistoryChars = 56 // a request in the history
)

// vmcBrokenTooPlaced: parts said with where they were settled in "BROKEN too", and in a line of parts broken
// together, at most (the rest are only named: their own words are in the settled list).
const vmcBrokenTooPlaced = 3

// vmcBriefData is what the brief is made from: the ledger's rounds as they are now, with everything in them
// that came from outside Chimera (names, requests, notes) shown as vmcShown says, so no part's name or page's
// words can start a line of its own or reach a terminal or a model as a code.
type vmcBriefData struct {
	l         *VMCLedger
	rounds    []VMCRound // every finished round that could be read, oldest first; the last is cur
	cur       VMCRound
	facts     VMCFacts // cur's facts (empty when they can't be read)
	base      *VMCRound
	baseFacts VMCFacts
	best      int  // the best round (vmcBriefBest), -1 for none
	scored    bool // whether best was decided by scores (only then is a round called the best)
	main      string
	pass      string       // what the round pictures show: the look when the rig has it, else the clay
	subject   string       // the subject's path, shown
	settled   []VMCSettled // settled.json's settlements, shown
}

// vmcBriefPic is a picture the brief could send: what it shows, and how big it is at a width.
type vmcBriefPic struct {
	role  int    // 1 then, 2 now, 3 a part's card: brief-<role>.png
	what  string // what it shows, for the words
	natW  int    // its width at its biggest
	size  func(maxW int) (w, h int)
	draw  func(maxW int) (*vmcBriefImage, error)
	floor int // the narrowest the budget may make it
}

// vmcBriefImage is a brief picture as drawn, with its labels (tests read them).
type vmcBriefImage struct {
	img    *image.RGBA
	plates []vmcPlate
}

// vmcBriefMade is a picture the brief made: its file and size.
type vmcBriefMade struct {
	role   int
	path   string
	what   string
	w, h   int
	tokens int
}

// Brief writes brief.md and its pictures (brief-N.png) for budget's reader, removes the brief pictures it
// didn't make this time, and gives them: the words, the pictures' full paths (brief-1, brief-2, brief-3
// as made, in that order) and what they take (the words by estimateTokens, the pictures by the budget's
// formula).
func (l *VMCLedger) Brief(budget VMCBudget) (VMCBriefOut, error) {
	d, err := l.vmcBriefData()
	if err != nil {
		return VMCBriefOut{}, err
	}
	budget = vmcBudgetOf(budget)
	chosen, widths := vmcFitBrief(d.pictures(), budget)
	var made []vmcBriefMade
	for i, p := range chosen {
		pic, err := p.draw(widths[i])
		if err != nil || pic == nil {
			continue // a picture that can't be made is left out: the words still say everything
		}
		path := l.BriefPicture(p.role)
		if err := vmcWritePNG(path, pic.img); err != nil {
			return VMCBriefOut{}, err
		}
		w, h := pic.img.Bounds().Dx(), pic.img.Bounds().Dy()
		made = append(made, vmcBriefMade{role: p.role, path: path, what: p.what, w: w, h: h,
			tokens: vmcPictureTokens(budget.Formula, w, h)})
	}
	// A chat template's codes (<|im_end|>) in a page's words or a part's name are broken, so the brief can't
	// end a model's turn (web_guard.go): Chimera's own words have none.
	text := breakTurnCodes(d.text(made))
	if err := vmcAtomicWrite(l.BriefPath(), []byte(text)); err != nil {
		return VMCBriefOut{}, err
	}
	l.vmcDropBriefPictures(made)
	out := VMCBriefOut{Text: text, Pictures: []string{}, Tokens: estimateTokens(text)}
	for _, m := range made {
		out.Pictures = append(out.Pictures, m.path)
		out.Tokens += m.tokens
	}
	return out, nil
}

// vmcBudgetOf is a budget with its blanks filled: qwen's formula, 1,500 tokens; a reader that doesn't
// see gets words.
func vmcBudgetOf(b VMCBudget) VMCBudget {
	if b.Formula == "" {
		b.Formula = vmcDefaultBudget.Formula
	}
	if b.MaxTokens <= 0 {
		b.MaxTokens = vmcDefaultBudget.MaxTokens
	}
	if !b.Sees {
		b.Formula = "words"
	}
	return b
}

var vmcBriefPictureRe = regexp.MustCompile(`^brief-([0-9]+)\.png$`)

// vmcDropBriefPictures removes the brief pictures this brief didn't make: an old brief-3 mustn't be taken
// for this round's.
func (l *VMCLedger) vmcDropBriefPictures(made []vmcBriefMade) {
	ents, err := os.ReadDir(l.Dir)
	if err != nil {
		return
	}
	for _, e := range ents {
		m := vmcBriefPictureRe.FindStringSubmatch(e.Name())
		if m == nil {
			continue
		}
		n, _ := strconv.Atoi(m[1])
		if !slices.ContainsFunc(made, func(b vmcBriefMade) bool { return b.role == n }) {
			os.Remove(filepath.Join(l.Dir, e.Name()))
		}
	}
}

// vmcBriefData reads what the brief is made from.
func (l *VMCLedger) vmcBriefData() (*vmcBriefData, error) {
	n, cur, err := l.Last()
	if err != nil {
		return nil, err
	}
	d := &vmcBriefData{l: l, cur: vmcShownRound(cur), main: l.Rig.Main, pass: "clay",
		subject: vmcShown(l.Rig.Subject), settled: vmcShownSettled(l.Settled.Settled)}
	if d.main == "" && len(l.Rig.Views) > 0 {
		d.main = l.Rig.Views[0].Name
	}
	if slices.Contains(l.Rig.Passes, "look") {
		d.pass = "look"
	}
	for _, k := range l.Rounds() {
		if k == n {
			break
		}
		if r, err := l.Round(k); err == nil {
			d.rounds = append(d.rounds, vmcShownRound(r))
		}
	}
	d.rounds = append(d.rounds, d.cur)
	d.cur.Broken = vmcStillSettled(d.cur.Broken, d.settled)
	facts, _ := l.Facts(n)
	d.facts = vmcShownFacts(facts)
	if cur.Base >= 0 && cur.Base != n {
		if b, err := l.Round(cur.Base); err == nil {
			b = vmcShownRound(b)
			d.base = &b
			baseFacts, _ := l.Facts(cur.Base)
			d.baseFacts = vmcShownFacts(baseFacts)
		}
	}
	d.best, d.scored = vmcBriefBest(d.rounds)
	return d, nil
}

// vmcBriefBest is the best round so far, by the ratchet's own rule (vmcBestRound, vmc_settle.go): among the
// rounds it kept that broke no settlement, the highest mean score (ties: the later), else the latest. The
// bool says whether scores decided it (only then is a round called the best). -1 when there's none.
func vmcBriefBest(rounds []VMCRound) (int, bool) {
	n := vmcBestRound(rounds)
	scored := slices.ContainsFunc(rounds, func(r VMCRound) bool {
		_, ok := vmcRatchetMean(r.Score)
		return ok && !r.Rejected && len(r.Broken) == 0
	})
	return n, scored
}

func vmcMeanScore(s map[string]float64) float64 {
	if len(s) == 0 {
		return 0
	}
	sum := 0.0
	for _, v := range s {
		sum += v
	}
	return sum / float64(len(s))
}

// ---------- which pictures, at what size ----------

// vmcFitBrief picks the brief's pictures and their widths for a budget: brief-2 first, then brief-1,
// then brief-3, all made smaller together, down to vmcPicFloor wide, until they fit the budget's tokens;
// then without brief-3; then brief-2 alone. A budget that doesn't fit even that, or a reader that doesn't
// see, gets no pictures. pics are in that order already.
func vmcFitBrief(pics []vmcBriefPic, budget VMCBudget) ([]vmcBriefPic, []int) {
	if budget.Formula == "words" || len(pics) == 0 {
		return nil, nil
	}
	sets := [][]vmcBriefPic{pics}
	if len(pics) == 3 || len(pics) == 2 && pics[1].role == 3 {
		sets = append(sets, pics[:len(pics)-1])
	}
	if len(pics) >= 2 && pics[1].role == 1 {
		sets = append(sets, pics[:1])
	}
	for _, set := range sets {
		for k := 0; k <= vmcGrid; k++ {
			widths := make([]int, len(set))
			total, floored := 0, true
			for i, p := range set {
				w := vmcFloor32(p.natW * (vmcGrid - k) / vmcGrid)
				if w <= p.floor {
					w = p.floor
				} else {
					floored = false
				}
				widths[i] = w
				pw, ph := p.size(w)
				total += vmcPictureTokens(budget.Formula, pw, ph)
			}
			if total <= budget.MaxTokens {
				// Sent in the order of their files: then, now, the card.
				order := make([]int, len(set))
				for i := range order {
					order[i] = i
				}
				sort.SliceStable(order, func(a, b int) bool { return set[order[a]].role < set[order[b]].role })
				out, ws := make([]vmcBriefPic, len(set)), make([]int, len(set))
				for i, j := range order {
					out[i], ws[i] = set[j], widths[j]
				}
				return out, ws
			}
			if floored {
				break
			}
		}
	}
	return nil, nil
}

// pictures are the pictures this round's brief could send, in the order they're kept when the budget is
// short: now, then, the card.
func (d *vmcBriefData) pictures() []vmcBriefPic {
	l, n := d.l, d.cur.N
	nowPic := d.viewPicture(n)
	if nowPic == nil {
		return nil
	}
	vw, vh := nowPic.Bounds().Dx(), nowPic.Bounds().Dy()
	var regions []VMCRegion
	for _, rg := range d.cur.Regions[d.main] {
		if image.Rect(rg.Box[0], rg.Box[1], rg.Box[0]+rg.Box[2], rg.Box[1]+rg.Box[3]).Overlaps(nowPic.Bounds()) {
			regions = append(regions, rg)
		}
	}
	regions = vmcBoxesWorthDrawing(vmcChangedNames(vmcJoinNearBoxes(regions, vmcBoxJoinGap), d.cur.Changes), d.cur.Changes, d.facts.Units)
	marks := d.brokenMarks()
	if n > 0 && len(regions) == 0 && len(marks) == 0 {
		return nil // nothing changed where a picture would show it: the words say so
	}
	label := fmt.Sprintf("ROUND %d", n)
	if d.scored && d.best == n {
		label += " BEST"
	}
	if d.cur.Rejected {
		label += " NOT KEPT"
	}
	viewSize := func(maxW int) (int, int) {
		_, _, cw, ch := vmcShotSize(vw, vh, maxW)
		return cw, ch
	}
	natW, _ := viewSize(vmcPicMax)
	now := vmcBriefPic{role: 2, natW: natW, size: viewSize, floor: min(natW, vmcPicFloor)}
	switch {
	case n == 0:
		now.what = fmt.Sprintf("round 0 from %s, the starting point", d.main)
	case len(regions) > 0:
		now.what = fmt.Sprintf("round %d from %s, what changed boxed in red and named", n, d.main)
	default:
		now.what = fmt.Sprintf("round %d from %s", n, d.main)
	}
	if len(marks) > 0 {
		var names []string
		for _, m := range marks {
			names = append(names, m.Name)
		}
		if len(names) == 1 {
			now.what += fmt.Sprintf(", and %s, a settled part that broke, traced in magenta", names[0])
		} else {
			now.what += fmt.Sprintf(", and %s, settled parts that broke, traced in magenta", vmcAndList(names, 3))
		}
	}
	now.draw = func(maxW int) (*vmcBriefImage, error) {
		img, plates := vmcDrawNow(nowPic, regions, marks, label, maxW)
		return &vmcBriefImage{img: img, plates: plates}, nil
	}
	pics := []vmcBriefPic{now}

	then := vmcBriefPic{role: 1, natW: natW, size: viewSize, floor: now.floor}
	var thenPic *image.RGBA
	var thenLabel string
	if t, ok := l.TargetFor(d.main); ok {
		if img, err := vmcDecodeTarget(l.TargetPath(t)); err == nil {
			thenPic, thenLabel = vmcOverGrey(img), "TARGET "+d.main
			then.what = "the target for " + d.main
		}
	}
	if thenPic == nil && d.base != nil {
		if pic := d.viewPicture(d.base.N); pic != nil {
			thenPic, thenLabel = pic, fmt.Sprintf("ROUND %d", d.base.N)
			then.what = fmt.Sprintf("round %d from %s, what it was compared with", d.base.N, d.main)
		}
	}
	if thenPic != nil {
		then.draw = func(maxW int) (*vmcBriefImage, error) {
			return &vmcBriefImage{img: vmcDrawThen(thenPic, vw, vh, maxW, thenLabel)}, nil
		}
		pics = append(pics, then)
	}
	if card, ok := d.cardPicture(nowPic); ok {
		pics = append(pics, card)
	}
	return pics
}

// viewPicture is round k's main view in the brief's pass, laid on grey (the clay when the look isn't
// there); nil when it can't be read.
func (d *vmcBriefData) viewPicture(k int) *image.RGBA {
	if pic, err := vmcReadOver(d.l.ViewPath(k, d.main, d.pass)); err == nil {
		return pic
	}
	if d.pass != "clay" {
		if pic, err := vmcReadOver(d.l.ViewPath(k, d.main, "clay")); err == nil {
			return pic
		}
	}
	return nil
}

// partMark is where part is in round k's main view: its pixels in the ids pass (facts give its colour),
// else its landmark box (pages).
func (d *vmcBriefData) partMark(k int, facts VMCFacts, part string) vmcMark {
	m := vmcMark{Name: part}
	vf := facts.Views[d.main]
	if hex, ok := vf.IDs[part]; ok {
		if ids, err := vmcReadPNG(d.l.ViewPath(k, d.main, "ids")); err == nil {
			m.Mask = vmcIDMask(ids, hex)
			m.Box = m.Mask.bounds
		}
	}
	if m.Mask.n == 0 {
		if b, ok := vf.Boxes[part]; ok && b[2] > 0 && b[3] > 0 {
			m.Box = image.Rect(b[0], b[1], b[0]+b[2], b[1]+b[3])
		}
	}
	return m
}

// brokenMarks are the settled parts that broke this round, to trace on brief-2: where they are now, or,
// when they're gone, where they were in the round compared with.
func (d *vmcBriefData) brokenMarks() []vmcMark {
	var out []vmcMark
	seen := map[string]bool{}
	for _, b := range d.cur.Broken {
		if seen[b.Part] {
			continue
		}
		seen[b.Part] = true
		m := d.partMark(d.cur.N, d.facts, b.Part)
		if m.Mask.n == 0 && m.Box.Empty() && d.base != nil {
			if was := d.partMark(d.base.N, d.baseFacts, b.Part); was.Mask.n > 0 || !was.Box.Empty() {
				m, m.Gone = was, true
			}
		}
		if m.Mask.n > 0 || !m.Box.Empty() {
			out = append(out, m)
		}
	}
	return out
}

// cardPicture is brief-3, the card of the first settled part that broke and can be seen in the main view:
// the part cropped the same way from the round it was settled in and now, and the markup that asked for
// it when there is one.
func (d *vmcBriefData) cardPicture(nowPic *image.RGBA) (vmcBriefPic, bool) {
	for _, b := range d.cur.Broken {
		if card, ok := d.cardOf(b, nowPic); ok {
			return card, true
		}
	}
	return vmcBriefPic{}, false
}

// cardOf is broken settlement b's card, when its part can be seen in the main view then or now.
func (d *vmcBriefData) cardOf(b VMCBroken, nowPic *image.RGBA) (vmcBriefPic, bool) {
	l := d.l
	vw, vh := nowPic.Bounds().Dx(), nowPic.Bounds().Dy()
	setPic := d.viewPicture(b.Since)
	if setPic == nil || setPic.Bounds().Dx() != vw || setPic.Bounds().Dy() != vh {
		return vmcBriefPic{}, false
	}
	setFacts, err := l.Facts(b.Since)
	setFacts = vmcShownFacts(setFacts)
	if err != nil {
		return vmcBriefPic{}, false
	}
	was := d.partMark(b.Since, setFacts, b.Part)
	now := d.partMark(d.cur.N, d.facts, b.Part)
	box := was.Box.Union(now.Box)
	if was.Box.Empty() {
		box = now.Box
	} else if now.Box.Empty() {
		box = was.Box
	}
	crop := vmcCardCrop(box, vw, vh)
	if crop.Empty() {
		return vmcBriefPic{}, false
	}
	panels := []vmcCardPanel{
		{Pic: setPic, Mark: &was, Label: fmt.Sprintf("R%d SETTLED", b.Since)},
		{Pic: nowPic, Mark: &now, Label: fmt.Sprintf("R%d NOW", d.cur.N)},
	}
	what := fmt.Sprintf("%s close up, in round %d when it was settled and now", b.Part, b.Since)
	if mk := d.markupPicture(b.Since, vw, vh); mk != nil {
		panels = append(panels, vmcCardPanel{Pic: mk, Label: fmt.Sprintf("R%d MARKUP", b.Since)})
		what += ", and the markup that asked for it"
	}
	size := func(maxW int) (int, int) {
		_, _, w, h := vmcCardLayout(len(panels), crop.Dx(), crop.Dy(), maxW)
		return w, h
	}
	natW, _ := size(vmcPicMax)
	return vmcBriefPic{role: 3, what: what, natW: natW, size: size, floor: min(natW, vmcPicFloor),
		draw: func(maxW int) (*vmcBriefImage, error) {
			img, plates := vmcDrawCard(b.Part, crop, panels, maxW)
			return &vmcBriefImage{img: img, plates: plates}, nil
		}}, true
}

// markupPicture is round k's markup over the main view at the view's size, laid over the picture it was
// drawn on when it's see-through (strokes alone), else over grey; nil when there's none.
func (d *vmcBriefData) markupPicture(k, vw, vh int) *image.RGBA {
	mk, err := vmcDecodeAny(d.l.MarkupPath(k, d.main))
	if err != nil {
		return nil
	}
	see := false
	for i := 3; i < len(mk.Pix); i += 4 {
		if mk.Pix[i] < 250 {
			see = true
			break
		}
	}
	out := image.NewRGBA(image.Rect(0, 0, vw, vh))
	vmcFill(out, out.Bounds(), vmcMidGrey)
	if see {
		if r, err := d.l.Round(k); err == nil && r.Base >= 0 {
			if pic := d.viewPicture(r.Base); pic != nil && pic.Bounds().Dx() == vw && pic.Bounds().Dy() == vh {
				copy(out.Pix, pic.Pix)
			}
		}
	}
	m := image.NewRGBA(image.Rect(0, 0, mk.Rect.Dx(), mk.Rect.Dy()))
	draw.Draw(m, m.Bounds(), mk, mk.Rect.Min, draw.Src)
	if m.Bounds().Dx() != vw || m.Bounds().Dy() != vh {
		m = vmcResize(m, vw, vh)
	}
	draw.Draw(out, out.Bounds(), m, image.Point{}, draw.Over)
	return out
}

// ---------- the words ----------

// text is the brief's words: the same shape every round, BROKEN lines first, then what's settled, what
// the round was asked and what changed, measured, what was said but not done, what's open, the rounds
// so far, the scores, and (when there are pictures) what each picture shows.
func (d *vmcBriefData) text(made []vmcBriefMade) string {
	var b strings.Builder
	r, n := d.cur, d.cur.N
	subject := d.subject
	fmt.Fprintf(&b, "[Chimera VMC: round %d of %s. Visual memory, kept by Chimera from fixed renders, not by you.]\n", n, subject)
	if r.Rejected {
		b.WriteString(d.rejectedLine() + "\n")
	}
	for _, line := range d.brokenLines() {
		b.WriteString(line + "\n")
	}
	// Then what went back and forth unasked (the cube grid, vmc_grid.go): worded to stop the seesaw, not to
	// order an undo.
	for _, line := range vmcBackForthLines(d.l.Rig.Grid, r, d.rounds) {
		b.WriteString(line + "\n")
	}
	if n == 0 && len(d.settled) == 0 {
		fmt.Fprintf(&b, "Round 0 of %s: the starting point. Nothing settled yet.\n", subject)
	} else {
		if n == 0 {
			fmt.Fprintf(&b, "Round 0 of %s: the starting point.\n", subject)
		}
		for _, line := range vmcSettledLines(d.settled, r, d.facts.Units) {
			b.WriteString(line + "\n")
		}
	}
	if n == 0 {
		for _, line := range d.startLines() {
			b.WriteString(line + "\n")
		}
	} else {
		if len(r.Unsettled) > 0 && !r.Rejected {
			fmt.Fprintf(&b, "Asked about again in round %d, so no longer settled: %s.\n", n, strings.Join(r.Unsettled, ", "))
		}
		for _, line := range d.changeSection() {
			b.WriteString(line + "\n")
		}
		for _, c := range r.Claims {
			if !c.Done {
				b.WriteString(vmcClaimLine(c) + "\n")
			}
		}
		if len(r.Open) > 0 {
			b.WriteString("Open: " + vmcJoinOpen(r.Open) + "\n")
		}
		for _, line := range d.historyLines() {
			b.WriteString(line + "\n")
		}
		if line := d.stillBusyLine(); line != "" {
			b.WriteString(line + "\n")
		}
	}
	if s := d.scoresLine(); s != "" {
		b.WriteString(s + "\n")
	}
	for _, note := range d.notes() {
		b.WriteString("Note: " + note + "\n")
	}
	if len(made) > 0 {
		// Each by what it shows, in the order they come (their files' order, brief-1.png first): a chat's
		// model gets the pictures, not the files, and can't open them.
		var parts []string
		for i, m := range made {
			parts = append(parts, fmt.Sprintf("%d %s", i+1, m.what))
		}
		b.WriteString("Pictures: " + strings.Join(parts, "; ") + ".\n")
	}
	return b.String()
}

// startLines are round 0's: the views, and the parts measured (Blender's: a model uses their names).
func (d *vmcBriefData) startLines() []string {
	var out []string
	var views []string
	for _, v := range d.l.Rig.Views {
		if v.Name == d.main && len(d.l.Rig.Views) > 1 {
			views = append(views, v.Name+" (the one pictured)")
		} else {
			views = append(views, v.Name)
		}
	}
	if len(views) > 0 {
		out = append(out, "Views, fixed from now on: "+strings.Join(views, ", ")+".")
	}
	if d.facts.Units == "m" && len(d.facts.Parts) > 0 {
		var names []string
		for _, p := range d.facts.Parts {
			names = append(names, p.Name)
		}
		out = append(out, fmt.Sprintf("Parts it measures (%d): %s.", len(names), vmcNameList(names, 40)))
	}
	return out
}

// rejectedLine says the ratchet didn't keep the round, why, and which round to work from.
func (d *vmcBriefData) rejectedLine() string {
	r := d.cur
	var before []VMCRound
	for _, o := range d.rounds {
		if o.N < r.N {
			before = append(before, o)
		}
	}
	work, scored := vmcBriefBest(before)
	if work < 0 {
		work = r.Base
	}
	why := "the ratchet undid it"
	switch {
	case len(r.Broken) > 0 && !slices.ContainsFunc(r.Broken, func(b VMCBroken) bool { return b.Empty == "" }):
		why = "it filled a space kept empty"
	case len(r.Broken) > 0:
		why = "it broke a settled part"
	case scored && len(r.Score) > 0:
		for _, o := range before {
			if views := vmcSharedViews(r, o); o.N == work && len(views) > 0 {
				why = fmt.Sprintf("it scored %.2f, below round %d's %.2f", vmcMeanOver(r.Score, views), work, vmcMeanOver(o.Score, views))
			}
		}
	}
	return fmt.Sprintf("Round %d wasn't kept: %s. Work from round %d's state%s.", r.N, why, work, d.keptStateWhere(work))
}

// keptStateWhere says where round n's state is kept (", kept at .vmc/rounds/0002/state/machine.blend"), so a
// model told to work from it can: nothing writes it back by itself outside a chat.
func (d *vmcBriefData) keptStateWhere(n int) string {
	p := filepath.Join(d.l.StateDir(n), filepath.FromSlash(d.l.Rig.Subject))
	if !fileExists(p) {
		return ""
	}
	if rel, err := filepath.Rel(d.l.Project, p); err == nil && vmcInside(d.l.Project, p) {
		p = rel
	}
	return ", kept at " + vmcShown(filepath.ToSlash(p))
}

// brokenLines are the round's broken settlements as the brief leads with them: those broken the same way
// together on one line (a whole machine moved: its settled parts all moved as one), at most vmcBrokenMax
// lines, the rest named in one.
func (d *vmcBriefData) brokenLines() []string {
	r := d.cur
	parents := map[string]string{}
	for _, p := range d.facts.Parts {
		parents[p.Name] = p.Parent
	}
	where := d.brokenWhere()
	type group struct {
		first VMCBroken
		parts []string
		since []int
	}
	var groups []*group
	for _, br := range r.Broken {
		if br.Empty != "" {
			groups = append(groups, &group{first: br, parts: []string{br.Part}, since: []int{br.Since}})
			continue
		}
		joined := false
		for _, g := range groups {
			if g.first.Empty == "" && g.first.Change == br.Change && g.first.Back == br.Back && br.Key == "" && g.first.Key == "" &&
				g.first.Near == br.Near && vmcBrokenFresh(r, g.first) == vmcBrokenFresh(r, br) {
				g.parts = append(g.parts, br.Part)
				g.since = append(g.since, br.Since)
				joined = true
				break
			}
		}
		if !joined {
			groups = append(groups, &group{first: br, parts: []string{br.Part}, since: []int{br.Since}})
		}
	}
	var out []string
	for i, g := range groups {
		if i == vmcBrokenMax {
			// Where the first few were settled, beside their names: the rest are only named.
			var rest []string
			placed := 0
			for _, h := range groups[i:] {
				if h.first.Empty != "" {
					rest = append(rest, fmt.Sprintf("the space kept empty %q", h.first.Empty))
					continue
				}
				for k, p := range h.parts {
					if w := where(vmcBrokenOf(h.first, p, h.since[k])).paren(); w != "" && placed < vmcBrokenTooPlaced {
						p += w
						placed++
					}
					rest = append(rest, p)
				}
			}
			out = append(out, fmt.Sprintf("BROKEN too: %s (see the settled list).", vmcAndList(rest, 6)))
			break
		}
		before := d.base != nil && slices.ContainsFunc(d.base.Broken, func(o VMCBroken) bool { return o.Part == g.first.Part })
		if len(g.parts) == 1 {
			out = append(out, vmcBrokenLineFor(g.first, r, d.settled, before, parents, where(g.first)))
			continue
		}
		var at []vmcWhere
		for k, p := range g.parts {
			at = append(at, where(vmcBrokenOf(g.first, p, g.since[k])))
		}
		out = append(out, vmcBrokenGroupLine(g.first, g.parts, g.since, r, before, at))
	}
	return out
}

// vmcBrokenOf is a part broken the same way as b, settled in round since (a group's other parts).
func vmcBrokenOf(b VMCBroken, part string, since int) VMCBroken {
	b.Part, b.Since = part, since
	return b
}

// vmcBrokenFresh says whether round r broke b itself (changed the part), rather than carrying a break on.
func vmcBrokenFresh(r VMCRound, b VMCBroken) bool {
	if b.Empty != "" {
		return b.Filled // a space kept empty: this round filled it
	}
	return slices.ContainsFunc(r.Changes, func(c VMCChange) bool { return c.Part == b.Part && c.Followed == "" })
}

// vmcBrokenGroupLine is settled parts broken the same way in one line: "BROKEN: Boom_Body, Track_L and
// Track_R moved 1.00 m along -X in round 5, together. They were settled in rounds 1 and 2." With at most
// vmcBrokenTooPlaced of them, where each was settled and is now (at, a part's each).
func vmcBrokenGroupLine(b VMCBroken, parts []string, since []int, r VMCRound, before bool, at []vmcWhere) string {
	var s strings.Builder
	fresh := vmcBrokenFresh(r, b)
	label := "BROKEN: "
	if fresh && b.Near != "" {
		label = "BROKEN? "
	}
	s.WriteString(label + vmcChangePhrase(vmcAndList(parts, 4), "", b.Change))
	if !fresh && before {
		s.WriteString(", and they aren't back yet.")
	} else {
		fmt.Fprintf(&s, " in round %d, together.", r.N)
	}
	slices.Sort(since)
	since = slices.Compact(since)
	var rounds []string
	for _, n := range since {
		rounds = append(rounds, strconv.Itoa(n))
	}
	if len(rounds) == 1 {
		fmt.Fprintf(&s, " They were settled in round %s.", rounds[0])
	} else {
		fmt.Fprintf(&s, " They were settled in rounds %s.", vmcAndList(rounds, len(rounds)))
	}
	if len(parts) <= vmcBrokenTooPlaced && len(at) == len(parts) {
		var each []string
		for k, p := range parts {
			if w := at[k].sentence(p); w != "" {
				each = append(each, w)
			}
		}
		if len(each) == len(parts) {
			s.WriteString(" " + strings.Join(each, "; ") + ".") // a name as it is, never capitalised
		}
	}
	s.WriteString("\n  ")
	switch {
	case fresh && b.Near != "":
		fmt.Fprintf(&s, "Round %d asked about %s, not about them: if the asked change didn't need them, put them back.", r.N, b.Near)
	case fresh && len(r.Asked.Parts) == 0 && strings.TrimSpace(r.Asked.Words) != "":
		fmt.Fprintf(&s, "Round %d's request didn't name them. Put them back, or ask the person; to change them on purpose, name them in a request, or unsettle them.", r.N)
	case fresh:
		fmt.Fprintf(&s, "Round %d wasn't asked to change them. Put them back, or ask the person.", r.N)
	default:
		s.WriteString("Put them back, or ask the person.")
	}
	if b.Back {
		s.WriteString(" They're going back toward how they were before the person asked to change them.")
	}
	return s.String()
}

// vmcBrokenLine is a broken settlement in words, as the brief leads with it. before says the round r was
// compared with had it broken already: unless r changed it again, it's the same break, not put back yet.
func vmcBrokenLine(b VMCBroken, r VMCRound, settled []VMCSettled, before bool) string {
	return vmcBrokenLineFor(b, r, settled, before, nil, vmcWhere{})
}

// vmcBrokenLineFor is vmcBrokenLine knowing what each part hangs from (parents): a break of a part whose
// parent the request asked about says so. at is where it was settled, where it is now and where it was before
// the person asked to change it (vmcBrokenWhere): told only how far it moved, a model put a handrail back where
// it was before it was fixed, four rounds running (the regression study's rerun, tests/vmc/ab/REPORT-2.md).
//
// A break near a part the round asked about (b.Near: the asked change may have needed it) is a question, not an
// order: "BROKEN? Stick resized … Round 6 asked about Bucket, not about Stick: if the asked change didn't need
// it, put it back." Told "Put it back" for such a part, a model undid the asked fix every time it obeyed (the
// regression study, tests/vmc/ab).
func vmcBrokenLineFor(b VMCBroken, r VMCRound, settled []VMCSettled, before bool, parents map[string]string, at vmcWhere) string {
	if b.Empty != "" {
		return vmcEmptyBrokenLine(b, r)
	}
	phrase := vmcChangePhrase(b.Part, "", b.Change)
	fresh := vmcBrokenFresh(r, b)
	var s strings.Builder
	label := "BROKEN: "
	if fresh && b.Near != "" {
		label = "BROKEN? "
	}
	s.WriteString(label + phrase)
	if !fresh && (before || vmcStillBroken(b, settled, r.N)) {
		s.WriteString(", and it isn't back yet")
	} else {
		fmt.Fprintf(&s, " in round %d", r.N)
	}
	s.WriteString(at.paren() + ".")
	// By hand when the settlement that broke was (not another of the same part's: an accepted fix and a value
	// set by hand can both be kept for a part).
	hand := b.By == "hand"
	if b.By == "" {
		for _, st := range settled {
			if st.Part == b.Part && st.Key == b.Key && st.By == "hand" {
				hand = true
			}
		}
	}
	switch {
	case hand && b.Request == "":
		fmt.Fprintf(&s, " It was settled by hand in round %d.", b.Since)
	case hand:
		fmt.Fprintf(&s, " It was settled by hand in round %d (%s).", b.Since, vmcQuote(b.Request, vmcAskedChars))
	case b.Request == "":
		fmt.Fprintf(&s, " It was settled in round %d.", b.Since)
	default:
		fmt.Fprintf(&s, " It was settled in round %d (%s).", b.Since, vmcQuote(b.Request, vmcAskedChars))
	}
	for _, st := range settled {
		if st.Part == b.Part && st.Key == b.Key && st.CoupledIn > 0 && st.CoupledIn < r.N && st.With != "" {
			fmt.Fprintf(&s, " It was settled again in round %d, as it changed with the asked %s.", st.CoupledIn, st.With)
		}
	}
	s.WriteString("\n  ")
	parent := ""
	seen := map[string]bool{b.Part: true}
	for p := parents[b.Part]; p != "" && !seen[p]; p = parents[p] {
		if slices.Contains(r.Asked.Parts, p) {
			parent = p
			break
		}
		seen[p] = true
	}
	switch {
	case slices.Contains(r.Asked.Parts, b.Part):
		fmt.Fprintf(&s, "Round %d asked about it, but it was settled by hand: check with the person before changing it.", r.N)
	case fresh && slices.Contains(r.Asked.Kept, b.Part):
		fmt.Fprintf(&s, "Round %d's request said to keep it, or that it's fine. Put it back as it was settled, or ask the person.", r.N)
	case fresh && b.Near != "":
		rel := ""
		switch {
		case b.Near == parent:
			rel = ", which it hangs from,"
		case vmcHangsFrom(b.Near, b.Part, parents):
			rel = ", which hangs from it,"
		}
		fmt.Fprintf(&s, "Round %d asked about %s%s not about %s: if the asked change didn't need it, put it back.", r.N, b.Near, vmcOr(rel, ","), b.Part)
		if hand {
			s.WriteString(" If it did, ask the person: they settled it by hand.")
		}
	case fresh && parent != "":
		fmt.Fprintf(&s, "Round %d asked about %s, which it hangs from, not about it. Put it back, or ask the person.", r.N, parent)
	case fresh && len(r.Asked.Parts) == 0 && strings.TrimSpace(r.Asked.Words) != "":
		fmt.Fprintf(&s, "Round %d's request didn't name it. Put it back, or ask the person; to change it on purpose, name it in a request, or unsettle it.", r.N)
	case fresh:
		fmt.Fprintf(&s, "Round %d wasn't asked to change it. Put it back, or ask the person.", r.N)
	default:
		s.WriteString("Put it back, or ask the person.")
	}
	if b.Back {
		rejected := ""
		if at.rejected != "" {
			rejected = " (" + at.rejected + ")"
		}
		fmt.Fprintf(&s, " It's going back toward how it was before round %d%s, which the person asked to change.", b.Since, rejected)
	}
	return s.String()
}

// ---------- where a broken part was settled ----------

// vmcWhere is where a broken settled part was when it was settled, where it is now, and where it was before
// the person asked to change it (said only of a break going back toward that), each in the measures that
// changed, in the units the brief uses: "z 1.625 to 1.675 m", "x 0.200 to 1.400 m, z 1.625 to 1.675 m", "Z
// angle 180°", a page's "y 120 to 200 px". Empty words when there's nothing to say.
type vmcWhere struct{ settled, now, rejected string }

// paren is where, as a BROKEN line says it after its change: " (settled at z 1.625 to 1.675 m; now z 1.125 to
// 1.175 m)", " (settled at …)" for a part that's gone, " (now at …)" for one settled as removed that's back.
func (w vmcWhere) paren() string {
	switch {
	case w.settled != "" && w.now != "":
		return " (settled at " + w.settled + "; now " + w.now + ")"
	case w.settled != "":
		return " (settled at " + w.settled + ")"
	case w.now != "":
		return " (now at " + w.now + ")"
	}
	return ""
}

// sentence is where, as a line of parts broken together says it of one: "Handrail_Front was settled at z 1.625
// to 1.675 m and is now at z 1.675 to 1.725 m".
func (w vmcWhere) sentence(part string) string {
	switch {
	case w.settled != "" && w.now != "":
		return part + " was settled at " + w.settled + " and is now at " + w.now
	case w.settled != "":
		return part + " was settled at " + w.settled
	case w.now != "":
		return part + " is now at " + w.now
	}
	return ""
}

// brokenWhere is vmcBrokenWhere over the brief's newest round: its facts and its settled list (nothing when its
// facts couldn't be read).
func (d *vmcBriefData) brokenWhere() func(VMCBroken) vmcWhere {
	if d.facts.Parts == nil {
		return func(VMCBroken) vmcWhere { return vmcWhere{} }
	}
	now := vmcStParts(d.facts.Parts)
	units := d.facts.Units
	if units == "" {
		units = "m"
	}
	scale := vmcSceneScale(d.facts)
	return func(b VMCBroken) vmcWhere { return vmcBrokenWhere(b, d.settled, now, units, scale) }
}

// vmcBrokenWhere is where broken settlement b's part was when it was settled and where it is now (now: the
// newest round's parts, by name), by what changed: the sides of its box along each axis they moved on (to the
// millimetre, or the page's pixel), when it moved or changed size or shape; the angles as Blender shows them,
// when it turned; its whole box when it's gone, or back after it was settled as removed. And, for a break going
// back toward the state the person asked to change, that state, by the same measures. Nothing for a value
// settled by hand (its line says its numbers), a space kept empty (what fills it), a state with no box, or a
// change no measure shows (a repaint).
func vmcBrokenWhere(b VMCBroken, settled []VMCSettled, now map[string]VMCPart, units string, scale float64) vmcWhere {
	if b.Empty != "" || b.Key != "" || now == nil {
		return vmcWhere{}
	}
	var se *VMCSettled
	for i := range settled {
		if s := &settled[i]; s.Part == b.Part && s.Key == "" && s.Empty == nil && (se == nil || s.Since == b.Since) {
			se = s
		}
	}
	if se == nil || se.Settled.Name == "" {
		return vmcWhere{}
	}
	was := se.Settled
	p, here := now[b.Part]
	all := []int{0, 1, 2}
	if units == "px" {
		all = []int{0, 1}
	}
	switch {
	case vmcSettleAbsent(was):
		if !here || !vmcCmpHasBox(p) {
			return vmcWhere{}
		}
		return vmcWhere{now: vmcWhereSpans([]VMCPart{p}, all, units)[0]}
	case !vmcCmpHasBox(was):
		return vmcWhere{}
	case !here:
		return vmcWhere{settled: vmcWhereSpans([]VMCPart{was}, all, units)[0]}
	}
	var placed, turned bool
	for _, c := range vmcPartChanges(was, p, scale, units) {
		switch c.Kind {
		case "moved", "resized", "reshaped", "mirrored":
			placed = true
		case "turned":
			turned = true
		}
	}
	states := []VMCPart{was, p}
	if b.Back && se.Rejected != nil && !vmcSettleAbsent(*se.Rejected) && vmcCmpHasBox(*se.Rejected) {
		states = append(states, *se.Rejected)
	}
	var axes []int
	if placed && vmcCmpHasBox(p) {
		step := 0.0005 // metres: what the millimetre the words keep can show
		if units == "px" {
			step = 0.5
		}
		for _, i := range all {
			if math.Abs(was.Box[0][i]-p.Box[0][i]) > step || math.Abs(was.Box[1][i]-p.Box[1][i]) > step {
				axes = append(axes, i)
			}
		}
	}
	words := vmcWhereSpans(states, axes, units)
	if turned && units != "px" {
		angles := vmcWhereAngles(states)
		for i := range words {
			words[i] = strings.Join(slices.DeleteFunc([]string{words[i], angles[i]}, func(s string) bool { return s == "" }), ", ")
		}
	}
	if words[0] == "" || words[1] == "" {
		return vmcWhere{}
	}
	w := vmcWhere{settled: words[0], now: words[1]}
	if len(words) > 2 {
		w.rejected = words[2]
	}
	return w
}

// vmcWhereSpans are each of states' box along axes in words, all to the same precision: "x 0.20 to 1.40 m, z
// 1.60 to 1.70 m" (to the centimetre when every side is on one, else to the millimetre), or a page's "y 120 to
// 200 px". "" each when there are no axes.
func vmcWhereSpans(states []VMCPart, axes []int, units string) []string {
	out := make([]string, len(states))
	if len(axes) == 0 {
		return out
	}
	num := func(v float64) string {
		return strconv.FormatFloat(math.Round(v), 'f', 0, 64)
	}
	if units != "px" {
		dec := 2
		for _, p := range states {
			for _, i := range axes {
				for _, v := range []float64{p.Box[0][i], p.Box[1][i]} {
					if c := v * 100; math.Abs(c-math.Round(c)) > 0.05 {
						dec = 3
					}
				}
			}
		}
		num = func(v float64) string {
			s := strconv.FormatFloat(v, 'f', dec, 64)
			if strings.Trim(s, "-0.") == "" {
				s = strings.TrimPrefix(s, "-")
			}
			return s
		}
	}
	unit := " m"
	if units == "px" {
		unit = " px"
	}
	for k, p := range states {
		var parts []string
		for _, i := range axes {
			parts = append(parts, fmt.Sprintf("%s %s to %s%s", [3]string{"x", "y", "z"}[i], num(p.Box[0][i]), num(p.Box[1][i]), unit))
		}
		out[k] = strings.Join(parts, ", ")
	}
	return out
}

// vmcWhereAngles are each of states' angles in words, as Blender shows a part's world rotation (XYZ, in
// degrees), the ones that differ between the first two: "Z angle 0°" and "Z angle 180°".
func vmcWhereAngles(states []VMCPart) []string {
	out := make([]string, len(states))
	if len(states) < 2 {
		return out
	}
	eul := make([][3]float64, len(states))
	for k, p := range states {
		eul[k] = vmcStQuat(p.Rot).euler()
	}
	deg := func(v float64) string {
		s := strconv.FormatFloat(math.Round(v*10)/10, 'f', -1, 64)
		if s == "-0" {
			s = "0"
		}
		return s + "°"
	}
	for i := 0; i < 3; i++ {
		if math.Abs(vmcStWrapDegrees(eul[0][i]-eul[1][i])) <= vmcPartTurnMin {
			continue
		}
		for k := range states {
			if out[k] != "" {
				out[k] += ", "
			}
			out[k] += [3]string{"X", "Y", "Z"}[i] + " angle " + deg(eul[k][i])
		}
	}
	return out
}

// vmcStillBroken says whether a settlement broke before round n and is still broken.
func vmcStillBroken(b VMCBroken, settled []VMCSettled, n int) bool {
	for _, st := range settled {
		if st.Part == b.Part && st.State == "broken" && st.BrokenIn > 0 && st.BrokenIn < n {
			return true
		}
	}
	return false
}

// vmcSettledLines are the settled list: broken first, then oldest first, a line each (at most
// vmcSettledMax), the rest by name.
func vmcSettledLines(settled []VMCSettled, r VMCRound, units string) []string {
	if len(settled) == 0 {
		if r.N == 0 {
			return nil
		}
		return []string{"Nothing is settled yet."}
	}
	list := slices.Clone(settled)
	sort.SliceStable(list, func(i, j int) bool {
		bi, bj := list[i].State == "broken", list[j].State == "broken"
		if bi != bj {
			return bi
		}
		if list[i].Since != list[j].Since {
			return list[i].Since < list[j].Since
		}
		return list[i].Part < list[j].Part
	})
	shown := list[:min(len(list), vmcSettledMax)]
	what := make([]string, len(shown))
	asked := make([]string, len(shown))
	nameW, roundW, askW := 0, 0, 0
	for i, s := range shown {
		roundW = max(roundW, len(fmt.Sprintf("round %d", s.Since)))
		what[i] = s.Part
		if s.Empty != nil {
			what[i] = vmcEmptyWhat(s)
		}
		if s.Key != "" {
			what[i] += " " + vmcSettledValueWords(s, units)
		}
		switch {
		case s.Request != "":
			asked[i] = vmcQuote(s.Request, vmcRequestChars)
		case s.By == "hand":
			asked[i] = "settled by hand"
		default:
			asked[i] = "-"
		}
		nameW = max(nameW, min(len([]rune(what[i])), 28))
		askW = max(askW, len([]rune(asked[i])))
	}
	out := []string{"Settled (fixed on request and accepted since; don't change unless asked):"}
	silent := false
	for i, s := range shown {
		state := "holds"
		switch {
		case s.State == "broken":
			state = "BROKEN"
		case r.Rejected && slices.ContainsFunc(r.Broken, func(b VMCBroken) bool { return b.Part == s.Part && b.Key == s.Key }):
			// The round that broke it wasn't kept: it holds in the state to work from.
			state = fmt.Sprintf("holds (round %d broke it, and wasn't kept)", r.N)
		case slices.Contains(r.Settled, s.Part) && !r.Rejected:
			state = "holds (new)"
		}
		// How it was settled, when that changes how firmly to hold it: by the person's silence (never said in
		// words to be right), and settled again as it changed with a part a request asked about.
		var how []string
		if s.By == "accepted" && s.Silent {
			how = append(how, fmt.Sprintf("settled by the person's silence after round %d", s.Since))
			silent = true
		}
		if s.CoupledIn > 0 && s.With != "" {
			how = append(how, fmt.Sprintf("settled again in round %d, as it changed with the asked %s", s.CoupledIn, s.With))
		}
		if len(how) > 0 {
			state += "; " + strings.Join(how, "; ")
		}
		out = append(out, fmt.Sprintf("  %s  %s  %s  %s", vmcPad(what[i], nameW), vmcPad(fmt.Sprintf("round %d", s.Since), roundW), vmcPad(asked[i], askW), state))
	}
	if silent {
		out = append(out, "  Settled by the person's silence: they stopped asking about it, but never said it's right. If a request needs it changed, change it and say so.")
	}
	if rest := list[len(shown):]; len(rest) > 0 {
		var names []string
		broken := 0
		for _, s := range rest {
			if s.Empty != nil {
				names = append(names, vmcEmptyWhat(s))
			} else {
				names = append(names, s.Part)
			}
			if s.State == "broken" {
				broken++
			}
		}
		state := "all holding"
		if broken > 0 {
			state = fmt.Sprintf("%d broken", broken)
		}
		out = append(out, fmt.Sprintf("  and %d more, %s: %s.", len(rest), state, vmcNameList(names, 30)))
	}
	return out
}

// vmcSettledValueWords is a value settled by hand: "dims.x 1.47 m (within 0.01)".
func vmcSettledValueWords(s VMCSettled, units string) string {
	unit := " " + units
	if strings.HasPrefix(s.Key, "angle.") {
		unit = "°"
	}
	if units == "" {
		unit = ""
	}
	return fmt.Sprintf("%s %s%s (within %s)", s.Key, vmcNumber(s.Want), unit, vmcNumber(s.Tol))
}

func vmcNumber(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) }

func vmcPad(s string, w int) string {
	if n := len([]rune(s)); n < w {
		return s + strings.Repeat(" ", w-n)
	}
	return s
}

// changeSection is what the round was asked and what changed, measured.
func (d *vmcBriefData) changeSection() []string {
	r := d.cur
	base := r.Base
	asked := d.askedWords()
	var cmpFailed string
	for _, note := range r.Notes {
		if strings.HasPrefix(note, "Couldn't compare with round") || strings.Contains(note, "facts couldn't be read, so nothing was compared") {
			cmpFailed = note
		}
	}
	var out []string
	switch {
	case cmpFailed != "":
		out = append(out, fmt.Sprintf("%s What changed couldn't be measured this round: %s", asked, strings.TrimSuffix(cmpFailed, ".")+"."))
	case len(r.Changes) > 0:
		out = append(out, asked+" What changed, measured:")
		for _, line := range vmcChangeLinesWith(r, vmcChangesMax, d.settled) {
			out = append(out, "  "+line)
		}
	case vmcHasRegions(r) && d.l.Rig.Kind == "picture":
		out = append(out, asked+" What changed, measured in its pixels:")
		for _, line := range d.regionLines() {
			out = append(out, "  "+line)
		}
	case vmcHasRegions(r):
		out = append(out, asked+" No part's measurements changed, but the pictures did:")
		for _, line := range d.regionLines() {
			out = append(out, "  "+line)
		}
	case d.base != nil && r.StateSum != "" && r.StateSum != d.base.StateSum:
		out = append(out, fmt.Sprintf("%s Its files changed since round %d, but nothing the views and parts show did.", asked, base))
	default:
		out = append(out, fmt.Sprintf("%s Nothing changed since round %d.", asked, base))
	}
	out = append(out, d.outOfFrameLines()...)
	out = append(out, vmcCubesLines(d.l.Rig.Grid, r)...)
	out = append(out, vmcBackForthAskedLines(d.l.Rig.Grid, r)...)
	return out
}

// stillBusyLine is the brief's line on the cube grid's blocks: which stayed still, which changes most
// (vmcCubesStillBusy, from the rounds' own records).
func (d *vmcBriefData) stillBusyLine() string {
	if d.l.Rig.Grid == nil {
		return ""
	}
	now, _ := vmcCubesOf(d.facts)
	return vmcCubesStillBusy(d.rounds, now, d.cur.N)
}

// askedWords is what the round was asked, as the change section opens with it.
func (d *vmcBriefData) askedWords() string {
	r := d.cur
	a := r.Asked
	who := ""
	if a.By == "model" {
		who = " (by the long task's review)"
	}
	var marks []string
	for _, m := range a.Markup {
		marks = append(marks, strings.TrimSuffix(strings.TrimPrefix(filepath.ToSlash(m), "markup/"), ".png"))
	}
	markup := ""
	if len(marks) > 0 {
		markup = fmt.Sprintf(" with a markup over %s", strings.Join(marks, " and "))
	}
	about := ""
	switch {
	case len(a.Parts) > 0 && len(a.Kept) > 0:
		about = fmt.Sprintf(" (about %s; to keep as it is: %s)", vmcNameList(a.Parts, 8), vmcNameList(a.Kept, 6))
	case len(a.Parts) > 0:
		about = fmt.Sprintf(" (about %s)", vmcNameList(a.Parts, 8))
	case len(a.Kept) > 0:
		about = fmt.Sprintf(" (to keep as it is: %s)", vmcNameList(a.Kept, 6))
	}
	switch {
	case a.Words != "":
		return fmt.Sprintf("Round %d was asked%s: %s%s%s.", r.N, who, vmcQuote(a.Words, vmcAskedChars), markup, about)
	case len(marks) > 0:
		return fmt.Sprintf("Round %d was asked%s by a markup over %s%s.", r.N, who, strings.Join(marks, " and "), about)
	case len(a.Parts) > 0:
		return fmt.Sprintf("Round %d was asked%s about %s.", r.N, who, vmcNameList(a.Parts, 8))
	}
	return fmt.Sprintf("Round %d had no request.", r.N)
}

func vmcHasRegions(r VMCRound) bool {
	for _, rg := range r.Regions {
		if len(rg) > 0 {
			return true
		}
	}
	return false
}

// regionLines say where a round's pictures changed when no part's measurements did (a picture subject,
// or a change the parts don't show): the views with changes, the main one first, the biggest places in
// each.
func (d *vmcBriefData) regionLines() []string {
	r := d.cur
	var views []string
	for v, rg := range r.Regions {
		if len(rg) > 0 {
			views = append(views, v)
		}
	}
	sort.Slice(views, func(i, j int) bool {
		if (views[i] == d.main) != (views[j] == d.main) {
			return views[i] == d.main
		}
		return views[i] < views[j]
	})
	var out []string
	for _, v := range views[:min(3, len(views))] {
		rg := slices.Clone(r.Regions[v])
		sort.SliceStable(rg, func(i, j int) bool { return rg[i].Pixels > rg[j].Pixels })
		var places []string
		for _, g := range rg[:min(3, len(rg))] {
			p := fmt.Sprintf("%d × %d px at %d, %d", g.Box[2], g.Box[3], g.Box[0], g.Box[1])
			if len(g.Parts) > 0 {
				p += " (around " + vmcAndList(g.Parts, 2) + ")"
			}
			places = append(places, p)
		}
		line := fmt.Sprintf("the %s view in %d place", v, len(rg))
		if len(rg) != 1 {
			line += "s"
		}
		line += ": " + strings.Join(places, "; ")
		if len(rg) > 3 {
			line += fmt.Sprintf("; and %d smaller", len(rg)-3)
		}
		out = append(out, line)
	}
	return out
}

// outOfFrameLines say which parts went out of the main view since the round compared with: its camera
// stays where it is, so a part that grows or moves out shows as that.
func (d *vmcBriefData) outOfFrameLines() []string {
	if d.base == nil {
		return nil
	}
	now, was := d.facts.Views[d.main], d.baseFacts.Views[d.main]
	var out []string
	for _, p := range slices.Sorted(slices.Values(now.Out)) {
		if slices.Contains(was.Out, p) || was.Pixels[p] == 0 {
			continue
		}
		said := slices.ContainsFunc(d.cur.Changes, func(c VMCChange) bool {
			return c.Part == p && strings.Contains(strings.ToLower(c.Words), "out of the")
		})
		if !said {
			out = append(out, fmt.Sprintf("%s is now out of the %s view (the views stay where they are).", p, d.main))
		}
	}
	return out
}

// vmcBriefChangeLines are a round's changes, a line each (at most most, then one line counting the rest
// by kind): the ones asked for first, then unasked changes to settled parts, then the other unasked ones,
// then the parts that moved with another, one line for each it moved with.
func vmcBriefChangeLines(r VMCRound, most int) []string { return vmcChangeLinesWith(r, most, nil) }

// vmcChangeLinesWith is vmcBriefChangeLines knowing what's settled now, so an unasked change to a settled
// part says so even when the change doesn't carry the round it was settled in.
func vmcChangeLinesWith(r VMCRound, most int, settled []VMCSettled) []string {
	// Asked or not is said only when the request named parts: words that name none ("make the accent colour
	// orange") may have asked for every change, and calling them "not asked" would mislead.
	asked := len(r.Asked.Parts) > 0 || slices.ContainsFunc(r.Changes, func(c VMCChange) bool { return c.Asked })
	brokenSince := map[string]int{} // a settled part to the round it was settled in
	for _, s := range settled {
		if s.Since <= r.N {
			if _, ok := brokenSince[s.Part]; !ok {
				brokenSince[s.Part] = s.Since
			}
		}
	}
	for _, b := range r.Broken {
		brokenSince[b.Part] = b.Since
	}
	var own []VMCChange
	var parents []string
	followers := map[string][]string{}
	turnedOnly := map[string]bool{}
	why := map[string]string{} // a page's: how its landmarks moved and why ("moved 40 px down as main grew")
	var shown []string         // a page's: the landmarks whose new background others show (vmcCmpBehind)
	showers := map[string][]string{}
	for _, c := range r.Changes {
		if c.Followed == "" {
			own = append(own, c)
			continue
		}
		if c.Kind == "restyled" {
			if _, ok := showers[c.Followed]; !ok {
				shown = append(shown, c.Followed)
			}
			showers[c.Followed] = vmcAddName(showers[c.Followed], c.Part)
			continue
		}
		if _, ok := followers[c.Followed]; !ok {
			parents = append(parents, c.Followed)
			turnedOnly[c.Followed] = true
		}
		followers[c.Followed] = vmcAddName(followers[c.Followed], c.Part)
		if c.Kind != "turned" {
			turnedOnly[c.Followed] = false
		}
		if w := strings.TrimSpace(c.Words); why[c.Followed] == "" && strings.HasPrefix(w, "moved ") &&
			!strings.HasPrefix(w, "moved with ") && strings.Contains(w, c.Followed) {
			why[c.Followed] = w
		}
	}
	rank := func(c VMCChange) int {
		_, settledPart := brokenSince[c.Part]
		switch {
		case c.Asked || c.With != "":
			return 0
		case c.Settled > 0 || settledPart:
			return 1
		}
		return 2
	}
	sort.SliceStable(own, func(i, j int) bool { return rank(own[i]) < rank(own[j]) })

	type line struct {
		text  string
		kinds []string
	}
	var lines []line
	for _, c := range own {
		text := vmcChangePhrase(c.Part, c.Kind, c.Words)
		var tags []string
		if asked {
			switch {
			case c.Asked:
				tags = append(tags, "asked")
			case c.With != "":
				tags = append(tags, "with the asked "+c.With)
			default:
				tags = append(tags, "not asked")
			}
		}
		if !c.Asked {
			if c.Settled > 0 {
				tags = append(tags, fmt.Sprintf("settled in round %d", c.Settled))
			} else if s, ok := brokenSince[c.Part]; ok {
				tags = append(tags, fmt.Sprintf("settled in round %d", s))
			}
		}
		if len(tags) > 0 {
			text += " (" + strings.Join(tags, "; ") + ")"
		}
		lines = append(lines, line{text, []string{c.Kind}})
	}
	for _, p := range parents {
		names := followers[p]
		verb := "moved"
		if turnedOnly[p] {
			verb = "turned"
		}
		kinds := make([]string, len(names))
		for i := range kinds {
			kinds[i] = "followed"
		}
		text := fmt.Sprintf("%s %s with %s", vmcAndList(names, 3), verb, p)
		if why[p] != "" {
			text = vmcAndList(names, 3) + " " + why[p]
		}
		lines = append(lines, line{text, kinds})
	}
	for _, p := range shown {
		names := showers[p]
		kinds := make([]string, len(names))
		for i := range kinds {
			kinds[i] = "shows"
		}
		verb, them := "shows", "it"
		if len(names) > 1 {
			verb, them = "show", "them"
		}
		lines = append(lines, line{fmt.Sprintf("%s %s %s's new background behind %s", vmcAndList(names, 3), verb, p, them), kinds})
	}
	var out []string
	for _, ln := range lines[:min(len(lines), most)] {
		out = append(out, ln.text)
	}
	if len(lines) > most {
		count := map[string]int{}
		total := 0
		for _, ln := range lines[most:] {
			for _, k := range ln.kinds {
				count[k]++
				total++
			}
		}
		var parts []string
		for _, k := range vmcKindOrder {
			if count[k] > 0 {
				parts = append(parts, fmt.Sprintf("%d %s", count[k], vmcKindCount(k)))
				delete(count, k)
			}
		}
		for _, k := range slices.Sorted(vmcKeys(count)) {
			parts = append(parts, fmt.Sprintf("%d %s", count[k], vmcKindCount(k)))
		}
		word := "changes"
		if total == 1 {
			word = "change"
		}
		out = append(out, fmt.Sprintf("and %d more %s: %s.", total, word, strings.Join(parts, ", ")))
	}
	return out
}

var vmcKindOrder = []string{"added", "removed", "renamed", "moved", "turned", "mirrored", "resized", "reshaped",
	"repainted", "modifiers", "hidden", "shown", "restyled", "retexted", "followed", "shows"}

// vmcKindVerb is a kind of change as the one plain verb a line says it with.
func vmcKindVerb(kind string) string {
	switch kind {
	case "modifiers":
		return "modifiers changed"
	case "retexted":
		return "reworded"
	case "shown":
		return "shown again"
	case "added", "removed", "renamed", "moved", "turned", "mirrored", "resized", "reshaped", "repainted", "hidden", "restyled":
		return kind
	}
	return "changed"
}

// vmcKindCount is a kind as the count of the rest says it: "3 moved", "2 moved with another part".
func vmcKindCount(kind string) string {
	switch kind {
	case "followed":
		return "moved with another part"
	case "shows":
		return "showing another part's new background"
	case "modifiers":
		return "with modifiers changed"
	case "retexted":
		return "reworded"
	case "shown":
		return "shown again"
	case "":
		return "changed"
	}
	return kind
}

// vmcVerbWords are the words a change's own words may start with that say the change already.
var vmcVerbWords = map[string]bool{"added": true, "removed": true, "renamed": true, "moved": true, "turned": true,
	"rotated": true, "mirrored": true, "flipped": true, "resized": true, "scaled": true, "reshaped": true,
	"repainted": true, "modifiers": true, "hidden": true, "shown": true, "restyled": true, "reworded": true,
	"is": true, "was": true, "went": true, "came": true, "changed": true, "back": true, "now": true}

// vmcChangePhrase is a change of part in words: its own words when they start with the verb ("Bucket
// turned 180° about Z"), else the kind's verb and its words ("Cab_Window_L resized: Z size 0.62 to 0.50 m").
func vmcChangePhrase(part, kind, words string) string {
	w := strings.TrimSpace(words)
	first := strings.ToLower(strings.TrimRight(strings.SplitN(w, " ", 2)[0], ".,:;"))
	switch {
	case w == "":
		return part + " " + vmcKindVerb(kind)
	case vmcVerbWords[first]:
		return part + " " + w
	}
	return part + " " + vmcKindVerb(kind) + ": " + w
}

// vmcClaimLine is something the model's note said it did that wasn't measured.
func vmcClaimLine(c VMCClaim) string {
	if c.Part != "" {
		return fmt.Sprintf("Said but not done: %s (%s didn't change).", vmcQuote(c.Said, 160), c.Part)
	}
	return fmt.Sprintf("Said but not done: %s (no part it names changed).", vmcQuote(c.Said, 160))
}

// vmcJoinOpen is the open requests in one line.
func vmcJoinOpen(open []string) string {
	var parts []string
	for _, o := range open[:min(len(open), 6)] {
		parts = append(parts, strings.TrimRight(strings.TrimSpace(o), "."))
	}
	s := strings.Join(parts, "; ")
	if len(open) > 6 {
		s += fmt.Sprintf("; and %d more", len(open)-6)
	}
	return s + "."
}

// historyLines are the rounds so far, a line each, the last vmcHistoryMax of them.
func (d *vmcBriefData) historyLines() []string {
	rs := d.rounds
	start := max(0, len(rs)-vmcHistoryMax)
	head := "Rounds so far:"
	if start > 0 {
		head = fmt.Sprintf("Rounds so far (the last %d of %d):", len(rs)-start, len(rs))
	}
	out := []string{head}
	for _, r := range rs[start:] {
		out = append(out, "  "+vmcHistoryLine(r, rs))
	}
	return out
}

// vmcHistoryLine is a round in a line: what it was asked, what changed, what settled or broke, and
// whether it was kept.
func vmcHistoryLine(r VMCRound, all []VMCRound) string {
	if r.N == 0 {
		return "R0: the starting point"
	}
	req := "(no request)"
	switch {
	case r.Asked.Words != "":
		req = vmcQuote(r.Asked.Words, vmcHistoryChars)
		if len(r.Asked.Markup) > 0 {
			req += " with a markup"
		}
	case len(r.Asked.Markup) > 0:
		req = "(a markup)"
	case len(r.Asked.Parts) > 0:
		req = "(about " + vmcNameList(r.Asked.Parts, 3) + ")"
	}
	what := vmcRoundSummary(r)
	var events []string
	if len(r.Settled) > 0 && !r.Rejected { // a round not kept settled nothing: its settling was undone
		events = append(events, "settled "+vmcNameList(r.Settled, 3))
	}
	var broke []string
	for _, b := range r.Broken {
		broke = vmcAddName(broke, b.Part)
	}
	if len(broke) > 0 {
		events = append(events, "broke "+vmcNameList(broke, 3))
	}
	for _, bf := range r.BackAndForth {
		if !bf.Asked && !r.Rejected {
			events = append(events, "back and forth "+vmcOr(vmcCubesAround(bf.Parts), "in the cube grid")+" (as in round "+strconv.Itoa(bf.Back)+")")
			break
		}
	}
	if r.Rejected {
		why := "not kept"
		if len(r.Broken) == 0 && len(r.Score) > 0 {
			if best, scored := vmcBriefBest(vmcRoundsBefore(all, r.N)); scored {
				for _, o := range all {
					if views := vmcSharedViews(r, o); o.N == best && len(views) > 0 {
						why = fmt.Sprintf("not kept (score %.2f, round %d's %.2f)", vmcMeanOver(r.Score, views), best, vmcMeanOver(o.Score, views))
					}
				}
			}
		}
		events = append(events, why)
	}
	line := fmt.Sprintf("R%d %s: %s", r.N, req, what)
	if len(events) > 0 {
		line += "; " + strings.Join(events, "; ")
	}
	return line
}

func vmcRoundsBefore(all []VMCRound, n int) []VMCRound {
	var out []VMCRound
	for _, r := range all {
		if r.N < n {
			out = append(out, r)
		}
	}
	return out
}

// vmcRoundSummary is what a round changed, by kind: the parts asked about first, then the rest marked
// not asked ("Cab_Window_L, Cab_Window_R resized; Bucket turned (not asked)").
func vmcRoundSummary(r VMCRound) string {
	asked := len(r.Asked.Parts) > 0 || slices.ContainsFunc(r.Changes, func(c VMCChange) bool { return c.Asked }) // as in vmcChangeLinesWith
	type group struct {
		kind  string
		asked bool
		names []string
	}
	var groups []*group
	find := func(kind string, a bool) *group {
		for _, g := range groups {
			if g.kind == kind && g.asked == a {
				return g
			}
		}
		g := &group{kind: kind, asked: a}
		groups = append(groups, g)
		return g
	}
	followed := 0
	for _, c := range r.Changes {
		if c.Followed != "" {
			followed++
			continue
		}
		g := find(c.Kind, c.Asked || c.With != "" || !asked)
		g.names = vmcAddName(g.names, c.Part)
	}
	sort.SliceStable(groups, func(i, j int) bool { return groups[i].asked && !groups[j].asked })
	var parts []string
	for _, g := range groups {
		s := vmcNameList(g.names, 3) + " " + vmcKindVerb(g.kind)
		if asked && !g.asked {
			s += " (not asked)"
		}
		parts = append(parts, s)
	}
	places, named := 0, false
	for _, rs := range r.Regions {
		for _, rg := range rs {
			places++
			named = named || len(rg.Parts) > 0
		}
	}
	switch {
	case len(parts) == 0 && places > 0 && !named: // a picture: it has no parts
		return "the picture changed in " + plural(places, "place")
	case len(parts) == 0 && vmcHasRegions(r):
		return "the pictures changed, no part's measurements"
	case len(parts) == 0:
		return "nothing changed"
	}
	return strings.Join(parts, "; ")
}

// scoresLine is the round's scores against the targets, each view with its best so far.
func (d *vmcBriefData) scoresLine() string {
	r := d.cur
	if len(r.Score) == 0 {
		return ""
	}
	views := slices.Sorted(vmcKeys(r.Score))
	sort.SliceStable(views, func(i, j int) bool { return views[i] == d.main && views[j] != d.main })
	var parts []string
	for _, v := range views {
		s := r.Score[v]
		bestN, best, scored := -1, math.Inf(-1), 0
		for _, o := range d.rounds {
			if os, ok := o.Score[v]; ok && !o.Rejected {
				scored++
				if os >= best {
					bestN, best = o.N, os
				}
			}
		}
		p := fmt.Sprintf("%s %.2f", v, s)
		switch {
		case bestN >= 0 && bestN != r.N && best > s:
			p += fmt.Sprintf(" (best %.2f, round %d)", best, bestN)
		case bestN == r.N && scored > 1:
			p += " (the best so far)"
		}
		parts = append(parts, p)
	}
	return "Scores: " + strings.Join(parts, ", ") + "."
}

// notes are the round's own notes worth a model's while: not the comparison's failure (the changes say
// it) nor the brief's own.
func (d *vmcBriefData) notes() []string {
	var out []string
	for _, note := range d.cur.Notes {
		switch {
		case strings.HasPrefix(note, "Couldn't compare with round"), strings.Contains(note, "facts couldn't be read, so nothing was compared"),
			strings.HasPrefix(note, "The brief couldn't be rebuilt"), strings.HasPrefix(note, "ledger.md couldn't be rebuilt"):
			continue
		}
		out = append(out, vmcShorten(note, 200))
		if len(out) == 3 {
			break
		}
	}
	return out
}

// ---------- small words ----------

// vmcRequestUnit is a piece of a request a back and forth can quote: a list item, or a sentence of the rest.
type vmcRequestUnit struct {
	text string
	item bool
}

// vmcRequestUnits are a request's list items ("- …", "* …", "• …", "1. …", "2) …", with the lines indented under
// them) and the sentences of its other lines, in order.
func vmcRequestUnits(words string) []vmcRequestUnit {
	var out []vmcRequestUnit
	inItem := false
	for _, line := range strings.Split(words, "\n") {
		text := vmcStOneLine(line)
		switch {
		case text == "":
			inItem = false
		case vmcListItemRe.MatchString(text):
			out = append(out, vmcRequestUnit{text: text, item: true})
			inItem = true
		case inItem && strings.TrimLeft(line, " \t") != line:
			out[len(out)-1].text += " " + text // the item goes on, indented
		default:
			inItem = false
			for _, s := range vmcStSentences(text) {
				out = append(out, vmcRequestUnit{text: s})
			}
		}
	}
	return out
}

var vmcListItemRe = regexp.MustCompile(`^(?:[-*•–]|[0-9]{1,2}[.)])\s`)

// vmcBackItems is a request's list items as one quote: the only one as it is, several each shortened to their
// share of vmcBackQuoteMax (three at most, then how many more), so each says what it was about.
func vmcBackItems(items []string) string {
	if len(items) == 1 {
		return items[0]
	}
	shown := items[:min(len(items), 3)]
	more := ""
	if len(items) > len(shown) {
		more = fmt.Sprintf(" (and %d more)", len(items)-len(shown))
	}
	share := max(24, (vmcBackQuoteMax-len(more))/len(shown)-1)
	var out []string
	for _, it := range shown {
		out = append(out, vmcShorten(it, share))
	}
	return strings.Join(out, " ") + more
}

var vmcSpaceRe = regexp.MustCompile(`\s+`)

// ---------- words from outside Chimera, as they're quoted ----------

// vmcShownRound is a round with everything in it that came from outside Chimera's own words (parts' names,
// the request, the model's note and claims, notes that quote a page) shown as vmcShown says, for the brief,
// ledger.md and the command to quote. A name always comes out the same, so a round's names still match its
// facts' (vmcShownFacts) and the settled list's (vmcShownSettled).
func vmcShownRound(r VMCRound) VMCRound {
	r.Asked.Words = vmcShown(r.Asked.Words)
	r.Asked.Parts = vmcShownList(r.Asked.Parts)
	r.Asked.Kept = vmcShownList(r.Asked.Kept)
	r.Asked.Markup = vmcShownList(r.Asked.Markup)
	if r.Changes != nil {
		cs := make([]VMCChange, len(r.Changes))
		for i, c := range r.Changes {
			c.Part, c.Words, c.Followed, c.With = vmcShown(c.Part), vmcShown(c.Words), vmcShown(c.Followed), vmcShown(c.With)
			cs[i] = c
		}
		r.Changes = cs
	}
	if r.Regions != nil {
		rg := make(map[string][]VMCRegion, len(r.Regions))
		for v, list := range r.Regions {
			out := make([]VMCRegion, len(list))
			for i, x := range list {
				x.Parts = vmcShownList(x.Parts)
				out[i] = x
			}
			rg[v] = out
		}
		r.Regions = rg
	}
	r.Note = vmcShown(r.Note)
	if r.Claims != nil {
		cl := make([]VMCClaim, len(r.Claims))
		for i, c := range r.Claims {
			c.Said, c.Part = vmcShown(c.Said), vmcShown(c.Part)
			cl[i] = c
		}
		r.Claims = cl
	}
	r.Settled, r.Unsettled, r.Open, r.Notes = vmcShownList(r.Settled), vmcShownList(r.Unsettled), vmcShownList(r.Open), vmcShownList(r.Notes)
	if r.Broken != nil {
		br := make([]VMCBroken, len(r.Broken))
		for i, b := range r.Broken {
			b.Part, b.Request, b.Change, b.Key, b.Near = vmcShown(b.Part), vmcShown(b.Request), vmcShown(b.Change), vmcShown(b.Key), vmcShown(b.Near)
			b.Empty = vmcShown(b.Empty)
			br[i] = b
		}
		r.Broken = br
	}
	if r.Cubes != nil {
		cs := make([]VMCCubeRegion, len(r.Cubes))
		for i, c := range r.Cubes {
			c.Before, c.After = vmcShownList(c.Before), vmcShownList(c.After)
			cs[i] = c
		}
		r.Cubes = cs
	}
	if r.BackAndForth != nil {
		bs := make([]VMCBackForth, len(r.BackAndForth))
		for i, bf := range r.BackAndForth {
			bf.Parts = vmcShownList(bf.Parts)
			bs[i] = bf
		}
		r.BackAndForth = bs
	}
	return r
}

// vmcShownPart is a part with its names and words shown as vmcShown says.
func vmcShownPart(p VMCPart) VMCPart {
	p.Name, p.Type, p.Parent, p.Collection = vmcShown(p.Name), vmcShown(p.Type), vmcShown(p.Parent), vmcShown(p.Collection)
	p.Mats = vmcShownList(p.Mats)
	p.Text, p.Font, p.Color, p.Bg = vmcShown(p.Text), vmcShown(p.Font), vmcShown(p.Color), vmcShown(p.Bg)
	return p
}

// vmcShownFacts is facts with their parts' names and words shown as vmcShown says (the names keyed by them in
// each view too).
func vmcShownFacts(f VMCFacts) VMCFacts {
	if f.Parts != nil {
		ps := make([]VMCPart, len(f.Parts))
		for i, p := range f.Parts {
			ps[i] = vmcShownPart(p)
		}
		f.Parts = ps
	}
	f.held = vmcShownList(f.held) // the parts round 0 left out, by the names they're shown by now
	if f.Views != nil {
		vs := make(map[string]VMCViewFacts, len(f.Views))
		for name, vf := range f.Views {
			out := VMCViewFacts{Out: vmcShownList(vf.Out)}
			if vf.IDs != nil {
				out.IDs = map[string]string{}
				for k, v := range vf.IDs {
					out.IDs[vmcShown(k)] = v
				}
			}
			if vf.Pixels != nil {
				out.Pixels = map[string]int{}
				for k, v := range vf.Pixels {
					out.Pixels[vmcShown(k)] = v
				}
			}
			if vf.Boxes != nil {
				out.Boxes = map[string][4]int{}
				for k, v := range vf.Boxes {
					out.Boxes[vmcShown(k)] = v
				}
			}
			vs[name] = out
		}
		f.Views = vs
	}
	f.Notes = vmcShownList(f.Notes)
	return f
}

// vmcShownSettled is settlements with their parts and the person's words shown as vmcShown says.
func vmcShownSettled(list []VMCSettled) []VMCSettled {
	if list == nil {
		return nil
	}
	out := make([]VMCSettled, len(list))
	for i, se := range list {
		se.Part, se.Key, se.Request, se.With = vmcShown(se.Part), vmcShown(se.Key), vmcShown(se.Request), vmcShown(se.With)
		se.Settled = vmcShownPart(se.Settled)
		if se.Rejected != nil {
			p := vmcShownPart(*se.Rejected)
			se.Rejected = &p
		}
		if se.Was != nil {
			p := vmcShownPart(*se.Was)
			se.Was = &p
		}
		if se.Empty != nil {
			e := *se.Empty
			e.Name, e.Between = vmcShown(e.Name), vmcShownList(e.Between)
			se.Empty = &e
		}
		out[i] = se
	}
	return out
}

// vmcShorten is s on one line, at most n characters, cut between words with "..." when it's longer.
func vmcShorten(s string, n int) string {
	s = strings.TrimSpace(vmcSpaceRe.ReplaceAllString(s, " "))
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	cut := string(r[:max(1, n-3)])
	if i := strings.LastIndex(cut, " "); i > n/2 {
		cut = cut[:i]
	}
	return strings.TrimRight(cut, " ,;:.") + "..."
}

// vmcQuote is a person's words in double quotes, shortened (their own double quotes made single, so the
// quote reads as one).
func vmcQuote(s string, n int) string {
	return `"` + vmcShorten(strings.ReplaceAll(s, `"`, `'`), n) + `"`
}

// vmcAndList is names as words: "A", "A and B", "A, B and C", "A, B and 3 more" (past most).
func vmcAndList(names []string, most int) string {
	switch {
	case len(names) == 0:
		return ""
	case len(names) == 1:
		return names[0]
	case len(names) <= most:
		return strings.Join(names[:len(names)-1], ", ") + " and " + names[len(names)-1]
	}
	keep := max(1, most-1)
	return strings.Join(names[:keep], ", ") + fmt.Sprintf(" and %d more", len(names)-keep)
}

// vmcNameList is names joined by commas, at most most of them, then "and N more".
func vmcNameList(names []string, most int) string {
	if len(names) <= most {
		return strings.Join(names, ", ")
	}
	return strings.Join(names[:most], ", ") + fmt.Sprintf(" and %d more", len(names)-most)
}

// vmcKeys are a map's keys, in no order (slices.Sorted sorts them).
func vmcKeys[V any](m map[string]V) func(func(string) bool) {
	return func(yield func(string) bool) {
		for k := range m {
			if !yield(k) {
				return
			}
		}
	}
}

// ---------- ledger.md ----------

// WriteLedgerMD writes ledger.md, the history for a person: the subject and its views, the filmstrip, what's
// settled now, then a section a round, newest first, with its pictures. It writes filmstrip.png beside it.
func (l *VMCLedger) WriteLedgerMD() error {
	var rounds []VMCRound
	for _, n := range l.Rounds() {
		if r, err := l.Round(n); err == nil {
			rounds = append(rounds, vmcShownRound(r))
		}
	}
	if len(rounds) == 0 {
		return errors.New("the visual memory has no rounds")
	}
	best, scored := vmcBriefBest(rounds)
	if !scored {
		best = -1
	}
	var b strings.Builder
	fmt.Fprintf(&b, "# Visual memory of %s\n\n", vmcShown(l.Rig.Subject))
	last := rounds[len(rounds)-1]
	fmt.Fprintf(&b, "%s, kept by Chimera since %s. %s, the last on %s. It takes %s on disk%s.\n", vmcCapital(vmcKindWords(l.Rig.Kind)),
		vmcSheetStamp(l.Rig.Made), plural(len(rounds), "round"), vmcSheetStamp(last.At), humanBytes(l.Size()), l.vmcLetGoWords(rounds))
	var views []string
	for _, v := range l.Rig.Views {
		s := v.Name
		if v.Width > 0 && v.Height > 0 {
			s += fmt.Sprintf(" (%d × %d)", v.Width, v.Height)
		}
		if v.Name == l.Rig.Main {
			s += ", the one the brief leads with"
		}
		views = append(views, s)
	}
	fmt.Fprintf(&b, "Views: %s. Passes: %s.\n", strings.Join(views, "; "), strings.Join(l.Rig.Passes, ", "))
	if l.Rig.Blender != "" {
		v := l.Rig.BlenderVersion
		if v == "" {
			v = "version unknown"
		}
		fmt.Fprintf(&b, "Rendered with Blender %s (%s).\n", vmcShown(v), vmcShown(l.Rig.Blender))
	}
	for _, t := range l.Rig.Targets {
		fmt.Fprintf(&b, "Target for %s: [%s](%s)", t.View, vmcPathBase(t.Image), t.Image)
		if t.Note != "" {
			fmt.Fprintf(&b, " (%s)", vmcShown(t.Note))
		}
		b.WriteString(".\n")
	}
	b.WriteString("The brief a model gets: [brief.md](brief.md).\n\n")

	film := l.vmcFilmstrip(rounds, best)
	if err := vmcWritePNG(filepath.Join(l.Dir, "filmstrip.png"), film); err != nil {
		fmt.Fprintf(&b, "(The filmstrip couldn't be made: %v.)\n\n", err)
	} else {
		fmt.Fprintf(&b, "![The %s view, round by round](filmstrip.png)\n\n", l.Rig.Main)
	}

	b.WriteString("## Settled now\n\n")
	if len(l.Settled.Settled) == 0 {
		b.WriteString("Nothing is settled yet.\n")
	}
	units := l.vmcUnitsNow(last.N) // once: read a settlement at a time, a big facts.json took minutes
	for _, st := range vmcShownSettled(l.Settled.Settled) {
		b.WriteString("- " + vmcSettledSentence(st, units) + "\n")
	}

	b.WriteString(l.vmcLedgerGrid(rounds))
	for i := len(rounds) - 1; i >= 0; i-- {
		r := rounds[i]
		b.WriteString("\n")
		b.WriteString(l.vmcLedgerRound(r, rounds, best))
	}
	return vmcAtomicWrite(l.LedgerMDPath(), []byte(breakTurnCodes(b.String())))
}

// vmcLetGoWords says which rounds' kept copies were let go to keep the visual memory small (pruneStates),
// for ledger.md's opening ("" when none were).
func (l *VMCLedger) vmcLetGoWords(rounds []VMCRound) string {
	var gone []int
	for _, r := range rounds {
		if !fileExists(l.StateDir(r.N)) {
			gone = append(gone, r.N)
		}
	}
	if len(gone) == 0 {
		return ""
	}
	return fmt.Sprintf("; the kept copies of %s were let go to keep it small (their pictures and records stay)", vmcRoundList(gone))
}

// vmcSettledSentence is a settlement as a person reads it in ledger.md: "Bucket: settled in round 6
// ("the teeth face the wrong way"), broken in round 12."
func vmcSettledSentence(st VMCSettled, units string) string {
	if st.Empty != nil {
		return vmcEmptySentence(st)
	}
	what := st.Part
	if st.Key != "" {
		what += " " + vmcSettledValueWords(st, units)
	}
	how := "settled"
	if st.By == "hand" {
		how = "settled by hand"
	}
	s := fmt.Sprintf("%s: %s in round %d", what, how, st.Since)
	if st.By == "accepted" && st.Silent {
		// ledger.md is the person's: the fix of round N was never named again after it.
		s = fmt.Sprintf("%s: settled by your silence after round %d", what, st.Since)
	}
	if st.Request != "" {
		s += fmt.Sprintf(" (%s)", vmcQuote(st.Request, 2000))
	}
	if st.CoupledIn > 0 && st.With != "" {
		s += fmt.Sprintf(", settled again in round %d as it changed with the asked %s", st.CoupledIn, st.With)
	}
	if st.State == "broken" {
		if st.BrokenIn > 0 {
			return s + fmt.Sprintf(", broken in round %d.", st.BrokenIn)
		}
		return s + ", broken."
	}
	return s + ", holds."
}

// vmcUnitsNow is the units of round n's facts ("m", "px"), "" when they can't be read.
func (l *VMCLedger) vmcUnitsNow(n int) string {
	if f, err := l.Facts(n); err == nil {
		return f.Units
	}
	return ""
}

// vmcLedgerRound is a round's section of ledger.md.
func (l *VMCLedger) vmcLedgerRound(r VMCRound, all []VMCRound, best int) string {
	var b strings.Builder
	title := fmt.Sprintf("Round %d", r.N)
	if r.N == best {
		title += ", the best so far"
	}
	if r.Rejected {
		title += ", not kept"
	}
	fmt.Fprintf(&b, "## %s\n\n%s.", title, vmcSheetStamp(r.At))
	if r.N == 0 {
		b.WriteString(" The starting point.\n")
	} else {
		a := r.Asked
		from := map[string]string{"words": "from the words", "markup": "from the markup", "hand": "given by hand", "model": "from the long task's review"}[a.By]
		switch {
		case a.Words != "" && len(a.Parts) > 0 && from != "":
			fmt.Fprintf(&b, " Asked: %s (parts: %s; %s).", vmcQuote(a.Words, 2000), strings.Join(a.Parts, ", "), from)
		case a.Words != "" && len(a.Parts) > 0:
			fmt.Fprintf(&b, " Asked: %s (parts: %s).", vmcQuote(a.Words, 2000), strings.Join(a.Parts, ", "))
		case a.Words != "":
			fmt.Fprintf(&b, " Asked: %s.", vmcQuote(a.Words, 2000))
		case len(a.Parts) > 0 && from != "":
			fmt.Fprintf(&b, " Asked about %s (%s).", strings.Join(a.Parts, ", "), from)
		case len(a.Parts) > 0:
			fmt.Fprintf(&b, " Asked about %s.", strings.Join(a.Parts, ", "))
		default:
			b.WriteString(" No request.")
		}
		for _, m := range a.Markup {
			fmt.Fprintf(&b, " Markup: [%s](rounds/%04d/%s).", vmcPathBase(m), r.N, filepath.ToSlash(m))
		}
		fmt.Fprintf(&b, " Compared with round %d.\n", r.Base)
		if len(r.Changes) > 0 {
			b.WriteString("\nWhat changed, measured:\n\n")
			for _, line := range vmcBriefChangeLines(r, len(r.Changes)) {
				b.WriteString("- " + line + "\n")
			}
		} else if vmcHasRegions(r) {
			b.WriteString("\nNo part's measurements changed, but the pictures did.\n")
		} else {
			b.WriteString("\nNothing measured changed.\n")
		}
	}
	if lines := vmcCubesLines(l.Rig.Grid, r); len(lines) > 0 {
		b.WriteString("\n" + lines[0] + "\n\n")
		for _, line := range lines[1:] {
			b.WriteString("- " + strings.TrimSpace(line) + "\n")
		}
	}
	var extra []string
	if g := l.Rig.Grid; g != nil {
		for _, bf := range r.BackAndForth {
			if bf.Asked {
				extra = append(extra, vmcBackForthAskedLine(*g, bf))
			} else {
				extra = append(extra, "Back and forth: "+vmcBackForthWords(*g, bf, all))
			}
		}
	}
	if len(r.Settled) > 0 && !r.Rejected {
		extra = append(extra, "Settled at this round: "+strings.Join(r.Settled, ", ")+".")
	}
	if len(r.Unsettled) > 0 && !r.Rejected {
		extra = append(extra, "No longer settled (asked about again): "+strings.Join(r.Unsettled, ", ")+".")
	}
	for _, br := range r.Broken {
		if br.Empty != "" {
			extra = append(extra, fmt.Sprintf("Filled the space kept empty %q (since round %d): %s.", br.Empty, br.Since, br.Change))
			continue
		}
		s := fmt.Sprintf("Broke: %s (settled in round %d", vmcChangePhrase(br.Part, "", br.Change), br.Since)
		if br.Request != "" {
			s += ", " + vmcQuote(br.Request, 200)
		}
		s += ")"
		if br.Back {
			s += ", going back toward what was asked to change"
		}
		extra = append(extra, s+".")
	}
	for _, c := range r.Claims {
		if !c.Done {
			extra = append(extra, vmcClaimLine(c))
		}
	}
	if len(r.Open) > 0 {
		extra = append(extra, "Open: "+vmcJoinOpen(r.Open))
	}
	if r.Rejected {
		extra = append(extra, "The ratchet didn't keep it: the next round was compared with the last round kept.")
	}
	if len(r.Score) > 0 {
		extra = append(extra, "Score: "+vmcScoreWords(r.Score)+".")
	}
	for _, n := range r.Notes {
		extra = append(extra, "Note: "+n)
	}
	if len(extra) > 0 {
		b.WriteString("\n" + strings.Join(extra, "\n") + "\n")
	}
	main := l.Rig.Main
	var pics []string
	if fileExists(l.ViewPath(r.N, main, "clay")) {
		pics = append(pics, fmt.Sprintf("![Round %d, %s](rounds/%04d/views/%s.clay.png)", r.N, main, r.N, main))
	}
	if fileExists(filepath.Join(l.ChangesDir(r.N), main+".png")) {
		pics = append(pics, fmt.Sprintf("![What changed in round %d, %s](rounds/%04d/changes/%s.png)", r.N, main, r.N, main))
	}
	if len(pics) > 0 {
		b.WriteString("\n" + strings.Join(pics, "\n") + "\n")
	}
	return b.String()
}

// vmcPathBase is the last part of a slash path.
func vmcPathBase(p string) string {
	p = filepath.ToSlash(p)
	if i := strings.LastIndex(p, "/"); i >= 0 {
		return p[i+1:]
	}
	return p
}

func vmcCapital(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

// vmcHangsFrom says whether part hangs from (is under) anc in parents.
func vmcHangsFrom(part, anc string, parents map[string]string) bool {
	seen := map[string]bool{part: true}
	for p := parents[part]; p != "" && !seen[p]; p = parents[p] {
		if p == anc {
			return true
		}
		seen[p] = true
	}
	return false
}
