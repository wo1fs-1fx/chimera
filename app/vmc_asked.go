package main

// The person's words and markup as parts, and the model's note checked against what was measured (vmc.go's
// Snap calls these). The why of a round is what the person asked, so these decide which parts a round was
// asked about: a part named there that then changes is a fix on request, which may settle (vmc_settle.go).
// So they lean to naming fewer parts rather than more: a part named by mistake is unsettled for nothing.

import (
	"image"
	"regexp"
	"slices"
	"sort"
	"strings"
	"unicode"
)

const (
	vmcCmpAskedMax    = 12      // parts a request names, at most
	vmcCmpMarkupGrow  = 3       // a stroke grown by this many pixels
	vmcCmpMarkupMin   = 20      // pixels of a part under strokes or inside loops that mark it
	vmcCmpMarkupShare = 1.0 / 3 // ...and a third as many as the part the mark is mostly on, unless it covers two thirds of it
	// A loop drawn round a part takes in the edges of the big parts beside it: inside a loop, a part the mark
	// isn't mostly on also needs this share of itself in it (the cab's edge inside a circle round the boom is
	// 7% of the cab, the ram half inside it 57%).
	vmcCmpMarkupLoopSelf = 0.25
	vmcCmpClaimsMax      = 20
	vmcCmpClaimSaidMax   = 200 // characters of a claim kept
	vmcCmpNoteLinesRead  = 400
)

// ---------- words to parts ----------

// vmcAskedParts are the parts the person's words ask about (parts: this round's and the last's together),
// the surest first, at most 12. A part is named by its name as it is ("Boom_Body"), or by its words: its main
// word (the last word of its name that says what it is: "door" of Cab_Door_L, "boom" of Boom_Body, whose
// "body" says nothing), with its other words, its side (L, R, Left, Front, Rear…) and what it hangs from
// telling it apart from parts with the same main word. A plural names them all ("the tracks"). A page's
// landmarks are named by their kind and words ("the nav", "the hero heading", "the pricing section"), its hero
// as the hero whatever it's called (vmcCmpCallHero). Common words never name anything, nor do colours and looks
// by themselves ("a dark espresso brown" says how a part is to look, not which), but as a part's own name, said
// as one ("the Gold plan", "the key light"). A part the words speak of only to keep it or to praise it ("don't
// touch the boom", "the boom looks perfect now") isn't asked about: vmcKeptParts gives those.
func vmcAskedParts(words string, parts []VMCPart) []string {
	return vmcCmpReadRequest(words, parts).asked
}

// vmcKeptParts are the parts the person's words speak of only to keep them as they are or to praise them:
// every clause that names them says don't, never, leave, keep, alone, as it is, or that they're fine, good,
// great, perfect, right or correct. Such a mention accepts a fix waiting for them, and keeps a settled one
// guarded (vmc_settle.go): asking about a part frees it for the round, and a praised boom must not be.
func vmcKeptParts(words string, parts []VMCPart) []string {
	return vmcCmpReadRequest(words, parts).kept
}

// vmcWordsAsk says whether the words ask for any change at all: "make it a bit longer" names no part but
// asks; "looks good, thanks" doesn't.
func vmcWordsAsk(words string) bool { return vmcCmpReadRequest(words, nil).asks }

// vmcWordsMoveTheWhole says whether the words ask for the whole subject to be moved ("move the whole
// excavator back a metre", "shift everything left"): a move word and a word for all of it.
func vmcWordsMoveTheWhole(words string) bool {
	return vmcCmpWholeRe.MatchString(words) && vmcCmpMoveRe.MatchString(words)
}

var (
	vmcCmpWholeRe = regexp.MustCompile(`(?i)\b(?:whole|entire|everything|all of it|all the parts|the lot|all together|altogether)\b`)
	vmcCmpMoveRe  = regexp.MustCompile(`(?i)\b(?:move|moved|moving|shift|shifted|slide|raise|lower|lift|drop|put|place|position|cent(?:er|re)|bring|push|pull|set)\b`)
)

// vmcCmpRequest is what a person's words ask, read clause by clause.
type vmcCmpRequest struct {
	asked, kept []string // the parts asked to change; the parts spoken of only to keep or praise them
	asks        bool     // a clause asks for something (with or without naming a part)
}

// vmcCmpReadRequest reads a person's words: which parts each clause names (vmcCmpNameParts), and whether that
// clause asks for a change or keeps what it names (vmcCmpClauses). A part named in any clause that asks is
// asked about; one named only in clauses that keep or praise is kept.
func vmcCmpReadRequest(words string, parts []VMCPart) vmcCmpRequest {
	return vmcCmpReadRequestIn(words, parts, nil)
}

// vmcCmpReadRoundRequest reads a round's request (Snap's), knowing which parts the round added: base is the round
// it's compared with, cur its own. A part the words ask to add ("add a testimonials section") is one of those, never
// one of its kind that was there before, and a part named as where it's to go ("under the coffees") is kept, not
// asked. With base's parts unknown, it reads as vmcCmpReadRequest does.
func vmcCmpReadRoundRequest(words string, base, cur VMCFacts) vmcCmpRequest {
	parts := vmcAllParts(base.Parts, cur.Parts)
	if base.Parts == nil {
		return vmcCmpReadRequestIn(words, parts, nil)
	}
	was := map[string]bool{}
	for _, p := range base.Parts {
		was[p.Name] = true
	}
	var gone, fresh []VMCPart
	for _, p := range cur.Parts {
		if !was[p.Name] {
			fresh = append(fresh, p)
		}
	}
	now := map[string]bool{}
	for _, p := range cur.Parts {
		now[p.Name] = true
	}
	for _, p := range base.Parts {
		if !now[p.Name] {
			gone = append(gone, p)
		}
	}
	units := cur.Units
	if units == "" {
		units = base.Units
	}
	renamed := vmcCmpRenames(gone, fresh, units) // a part renamed this round wasn't added
	added := map[string]bool{}
	for _, p := range fresh {
		if _, ok := renamed[p.Name]; !ok && p.Name != "" {
			added[p.Name] = true
		}
	}
	return vmcCmpReadRequestIn(words, parts, added)
}

// vmcCmpReadRequestIn is vmcCmpReadRequest knowing the parts the round added (nil: not known).
func vmcCmpReadRequestIn(words string, parts []VMCPart, added map[string]bool) vmcCmpRequest {
	if strings.TrimSpace(words) == "" {
		return vmcCmpRequest{}
	}
	toks := vmcCmpWordTokens(words)
	clauses := vmcCmpClauses(toks)
	var req vmcCmpRequest
	if len(parts) == 0 {
		for _, c := range clauses {
			req.asks = req.asks || c.pol == vmcPolAsk && c.content && !c.little
		}
		return req
	}
	found, partTok, newAt := vmcCmpNameParts(words, toks, parts, added)
	clauseOf := make([]int, len(toks))
	for i, c := range clauses {
		for k := c.from; k < c.to; k++ {
			clauseOf[k] = i
		}
	}
	// Each clause's parts, for the clauses that take their polarity from a neighbour.
	partsIn := make([][]string, len(clauses))
	for _, f := range found {
		for _, k := range f.toks {
			partsIn[clauseOf[k]] = vmcAddName(partsIn[clauseOf[k]], f.part)
		}
	}
	pol := vmcCmpSettlePolarity(toks, clauses, partsIn, partTok)
	for i, c := range clauses {
		req.asks = req.asks || pol[i] == vmcPolAsk && c.content && !c.little
	}
	for _, f := range found {
		asked := false
		for _, k := range f.toks {
			// A part named as what another is compared with ("make the arm as long as the boom") isn't asked
			// about: the boom is the measure, not the thing to change. Nor is one named as where something new
			// is to go ("add a section under the coffees").
			if pol[clauseOf[k]] != vmcPolKeep && !vmcCmpReference(toks, clauses[clauseOf[k]].from, k) && !vmcCmpWhereNew(toks, newAt, k) {
				asked = true
			}
		}
		if asked {
			req.asked = append(req.asked, f.part)
		} else {
			req.kept = append(req.kept, f.part)
		}
	}
	if len(req.asked) > vmcCmpAskedMax {
		req.asked = req.asked[:vmcCmpAskedMax]
	}
	if len(req.kept) > vmcCmpAskedMax {
		req.kept = req.kept[:vmcCmpAskedMax]
	}
	return req
}

// vmcCmpFound is a part the words name, and the tokens that named it (the first token at or after a match of
// its own name).
type vmcCmpFound struct {
	part string
	toks []int
}

// vmcCmpNameParts are the parts the words name, the surest first (the caller keeps at most 12 asked and 12
// kept), each with the tokens that named it, which tokens are part words (a part's name, kind, side, other
// words or what it hangs from, as they named it), and which name the kind of a part to add (vmcCmpNewThing),
// when added (the parts the round added) is known.
func vmcCmpNameParts(words string, toks []vmcCmpToken, parts []VMCPart, added map[string]bool) ([]vmcCmpFound, []bool, []bool) {
	partTok := make([]bool, len(toks))
	byName := map[string]VMCPart{}
	var order []string
	for _, p := range parts {
		if _, ok := byName[p.Name]; ok || p.Name == "" {
			continue
		}
		byName[p.Name] = p
		order = append(order, p.Name)
	}
	names := make([]vmcCmpNameWords, 0, len(order))
	for _, n := range order {
		names = append(names, vmcCmpPartWords(byName[n], byName))
	}
	vmcCmpCallHero(names, byName, order)

	type found struct {
		conf  float64
		first int
		toks  []int
	}
	best := map[string]*found{}
	note := func(part string, conf float64, tok int) {
		at := toks[tok].at
		f := best[part]
		if f == nil {
			f = &found{conf: conf, first: at}
			best[part] = f
		} else if conf > f.conf || conf == f.conf && at < f.first {
			f.conf, f.first = conf, at
		}
		if !slices.Contains(f.toks, tok) {
			f.toks = append(f.toks, tok)
		}
	}

	// A part's own name, written as it is ("Boom_Body", "Cab.Window.001"). A name that's one plain word ("Cab")
	// is a word like any other: "the cab windows" isn't the cab.
	low := strings.ToLower(vmcCmpPrepWords(words))
	for _, n := range names {
		if vmcCmpPlainWord(n.part) {
			continue
		}
		name := strings.ToLower(n.part)
		for from := 0; from < len(low); {
			at := vmcCmpWholeWord(low[from:], name)
			if at < 0 {
				break
			}
			if k := vmcCmpTokenAt(toks, from+at); k >= 0 {
				note(n.part, 10, k)
				for j := k; j < len(toks) && toks[j].at < from+at+len(name); j++ {
					partTok[j] = !toks[j].sep
				}
			}
			from += at + len(name)
		}
	}

	mainsOf := map[string][]int{} // a word to the parts (indexes in names) whose main word it is
	ownOf := map[string][]int{}   // a word to the parts it's another word of
	weakOf := map[string][]int{}
	for i, n := range names {
		for _, m := range n.mains {
			mainsOf[m] = vmcCmpAddIndex(mainsOf[m], i)
		}
		for _, m := range n.mods {
			ownOf[m] = vmcCmpAddIndex(ownOf[m], i)
		}
		for _, m := range n.weak {
			weakOf[m] = vmcCmpAddIndex(weakOf[m], i)
		}
	}
	// A word before a main word that's one of that main word's parts' other words is part of that name ("boom"
	// in "boom ram", "cab" in "cab windows"), not a part of its own.
	isMain := func(i int) bool {
		if i < 0 || i >= len(toks) || toks[i].stop || toks[i].sep || len(mainsOf[toks[i].w]) == 0 {
			return false
		}
		if toks[i].look {
			// A colour or a look names a part (the light, an orange) only said as a thing: first in what's said,
			// or after "the", a possessive or the part's own other word ("the light is too strong", "the scene's
			// light", "the key light"), and not before a colour or a part's kind; never as how something looks
			// ("make the cube light blue", "make the table orange").
			prev, next := vmcCmpPrevWord(toks, i), vmcCmpNextWord(toks, i)
			named := prev < 0 || vmcCmpDefinite[toks[prev].raw] || toks[prev].poss ||
				slices.ContainsFunc(mainsOf[toks[i].w], func(c int) bool {
					return vmcCmpHasWord(names[c].mods, toks[prev].w) || vmcCmpHasWord(names[c].context, toks[prev].w)
				})
			if !named || next >= 0 && (toks[next].look && !vmcCmpToneWords[toks[next].w] || len(mainsOf[toks[next].w]) > 0) {
				return false
			}
		}
		if j := vmcCmpNextWord(toks, i); j >= 0 && len(mainsOf[toks[j].w]) > 0 {
			for _, c := range mainsOf[toks[j].w] {
				if vmcCmpHasWord(names[c].mods, toks[i].w) || vmcCmpHasWord(names[c].context, toks[i].w) {
					return false
				}
			}
		}
		return true
	}
	wordsAt := func(idx []int) map[string]bool {
		ws := map[string]bool{}
		for _, j := range idx {
			ws[toks[j].w] = true
		}
		return ws
	}
	// A word that's otherwise a common one is still a part's own id or class right before its kind ("the
	// about section" is section#about, not every section).
	idWords := func(i int, cands []int) []int {
		var out []int
		for j := i - 1; j >= 0 && j >= i-2; j-- {
			t := toks[j]
			if t.sep || !t.stop || len([]rune(t.w)) < 3 {
				break
			}
			for _, c := range cands {
				if vmcCmpHasWord(names[c].mods, t.w) {
					out = append(out, j)
					break
				}
			}
		}
		return out
	}

	used := make([]bool, len(toks))
	lastMain, lastPicked := -1, []int(nil) // the last mention, for "the right one" after it
	mention := func(i int, cands []int, around []int, plural bool) []int {
		picked, narrowed, full := vmcCmpNarrow(names, cands, wordsAt(around))
		if !plural && !full && len(picked) > vmcCmpEitherMost && vmcCmpAllLandmarks(names, picked) {
			// "the hero's heading" on a page of fifteen headings, nothing in the words telling which (a hero
			// known by its class, which a landmark's name doesn't carry), or "the pricing heading" over the
			// section's own and its three cards': not every one. Named, each one not changed would go in the
			// brief as asked and not done yet, for the model to go and change. The one heading above the rest
			// is what "the heading" means then; any other kind of landmark among so many, none.
			picked = vmcCmpTopHeading(names, picked, toks[i].w)
		}
		var conf float64
		switch {
		case len(picked) == 0:
			return nil
		case full:
			conf = 5
		case narrowed > 0:
			conf = 3 + 0.1*float64(narrowed)
		case len(picked) == 1:
			conf = 3
		case plural:
			conf = 2.5 // "the tracks": all of them
		default:
			conf = 1.5 // "the window", with two windows: either may be meant
		}
		partTok[i] = true
		for _, c := range picked {
			note(names[c].part, conf, i)
			n := names[c]
			for _, j := range around {
				w := toks[j].w
				if vmcCmpHasWord(n.mains, w) || vmcCmpHasWord(n.mods, w) || vmcCmpHasWord(n.sides, w) || vmcCmpHasWord(n.context, w) {
					partTok[j] = true
				}
			}
		}
		return picked
	}
	newAt := make([]bool, len(toks))
	for i, t := range toks {
		if added != nil && isMain(i) && vmcCmpNewThing(toks, i) {
			// "Add a testimonials section with three quotes": the section the round added, if it did, not one of
			// the page's sections that were there; the words that say what it's to be tell only among those, up
			// to where it's to go ("under the coffees", vmcCmpWhereNew).
			newAt[i], used[i] = true, true
			var around []int
			for _, j := range vmcCmpAround(toks, i, isMain, false) {
				if j < i || !slices.ContainsFunc(toks[i:j], func(t vmcCmpToken) bool { return vmcCmpPlaceWords[t.raw] }) {
					around, used[j] = append(around, j), true
				}
			}
			var made []int
			for _, c := range mainsOf[t.w] {
				if added[names[c].part] {
					made = append(made, c)
				}
			}
			if len(made) > 0 {
				mention(i, made, around, t.plural)
			}
			continue
		}
		if isMain(i) {
			around := append(vmcCmpAround(toks, i, isMain, false), idWords(i, mainsOf[t.w])...)
			used[i] = true
			for _, j := range around {
				used[j] = true
			}
			if picked := mention(i, mainsOf[t.w], around, t.plural); picked != nil {
				lastMain, lastPicked = i, picked
			}
			continue
		}
		// "the left track is fine, fix the right one": "one" is the last part's kind again, told apart by the
		// words round it ("the other one": not the one named before).
		if (t.raw == "one" || t.raw == "ones") && lastMain >= 0 && !vmcCmpClauseHasMain(toks, i, isMain) {
			cands := mainsOf[toks[lastMain].w]
			if j := vmcCmpPrevWord(toks, i); j >= 0 && toks[j].raw == "other" {
				var rest []int
				for _, c := range cands {
					if !slices.Contains(lastPicked, c) {
						rest = append(rest, c)
					}
				}
				cands = rest
			}
			around := vmcCmpAround(toks, i, isMain, false)
			used[i] = true
			for _, j := range around {
				used[j] = true
			}
			mention(i, cands, around, t.raw == "ones")
		}
	}

	// A word that's only one of some parts' other words ("the engine" for Engine_House), or a generic one ("the
	// body"), names them when nothing else took it and it doesn't name too many to mean one thing. A colour or a
	// look names only a page's landmark it's the name of (vmcCmpTitled: "the Gold plan" on a page whose cards
	// are Gold, Silver and Bronze), and only said as a name (vmcCmpAsName): never as how something's to look.
	type source struct {
		by   map[string][]int
		conf float64
		max  int
	}
	plain, colours := []source{{ownOf, 1, 6}, {weakOf, 0.5, 4}}, []source{{vmcCmpTitled(names, byName), 1, 6}}
	for i, t := range toks {
		if used[i] || t.stop || t.sep || len(mainsOf[t.w]) > 0 || t.look && !vmcCmpAsName(toks, i) {
			continue
		}
		by := plain
		if t.look {
			by = colours
		}
		for _, f := range by {
			cands := f.by[t.w]
			if len(cands) == 0 {
				continue
			}
			picked, narrowed, _ := vmcCmpNarrow(names, cands, wordsAt(vmcCmpAround(toks, i, isMain, true)))
			if own := vmcCmpCalled(names, picked, t.w); len(own) > 0 {
				picked = own // "the pricing cards": section#pricing, not the header and nav whose links say Pricing
			}
			if len(picked) == 0 || len(picked) > f.max && narrowed == 0 {
				break
			}
			partTok[i] = true
			for _, c := range picked {
				note(names[c].part, f.conf+0.1*float64(narrowed), i)
			}
			if j := i + 1; t.look && j < len(toks) && !toks[j].sep {
				used[j] = true // the word it's the name with ("the Gold plan"): that part, not one of its own
			}
			break
		}
	}

	out := make([]string, 0, len(best))
	for p := range best {
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := best[out[i]], best[out[j]]
		if a.conf != b.conf {
			return a.conf > b.conf
		}
		if a.first != b.first {
			return a.first < b.first
		}
		return out[i] < out[j]
	})
	res := make([]vmcCmpFound, 0, len(out))
	for _, p := range out {
		res = append(res, vmcCmpFound{part: p, toks: best[p].toks})
	}
	return res, partTok, newAt
}

// vmcCmpEitherMost is how many parts a mention of one ("the window", "the heading") may name when nothing in the
// words tells which: two windows, either may be meant; a page's fifteen headings, not all of them.
const vmcCmpEitherMost = 3

// vmcCmpAllLandmarks says the parts picked are all a page's landmarks.
func vmcCmpAllLandmarks(names []vmcCmpNameWords, picked []int) bool {
	for _, c := range picked {
		if !names[c].page {
			return false
		}
	}
	return len(picked) > 0
}

// vmcCmpTopHeading is what a mention of one heading ("the heading", "the title") means among many: the one of
// the highest rank among them (the page's h1, or a section's own h2 over its cards' h3s), when there's one.
// Any other mention among many, or several of that rank: none.
func vmcCmpTopHeading(names []vmcCmpNameWords, picked []int, word string) []int {
	switch word {
	case "heading", "title", "headline":
	default:
		return nil
	}
	top, at := 7, []int(nil)
	for _, c := range picked {
		for i, h := range []string{"h1", "h2", "h3", "h4", "h5", "h6"} {
			if level := i + 1; vmcCmpHasWord(names[c].mains, h) {
				if level < top {
					top, at = level, nil
				}
				if level == top {
					at = append(at, c)
				}
				break
			}
		}
	}
	if len(at) != 1 {
		return nil
	}
	return at
}

// vmcCmpCalled are the landmarks among picked whose own id is the word: what's called that, where the others
// only say it in their text (a nav whose link reads Pricing isn't the pricing section).
func vmcCmpCalled(names []vmcCmpNameWords, picked []int, word string) []int {
	var out []int
	for _, c := range picked {
		if vmcCmpHasWord(names[c].ids, word) {
			out = append(out, c)
		}
	}
	return out
}

// vmcCmpTokenAt is the token at or after a place in the (prepared) words, -1 for none.
func vmcCmpTokenAt(toks []vmcCmpToken, at int) int {
	for k, t := range toks {
		if !t.sep && t.at >= at {
			return k
		}
	}
	return -1
}

// vmcCmpClauseHasMain says whether the clause token i is in names a part's kind itself.
func vmcCmpClauseHasMain(toks []vmcCmpToken, i int, isMain func(int) bool) bool {
	for j := i - 1; j >= 0 && !toks[j].sep; j-- {
		if isMain(j) {
			return true
		}
	}
	for j := i + 1; j < len(toks) && !toks[j].sep; j++ {
		if isMain(j) {
			return true
		}
	}
	return false
}

// vmcCmpReference says whether token k, in a clause starting at from, comes after the clause compares with
// something: "as long as the boom", "longer than the boom", "like the boom", "to match the boom", "the same
// as the arm".
func vmcCmpReference(toks []vmcCmpToken, from, k int) bool {
	for j := from; j < k; j++ {
		switch toks[j].raw {
		case "than", "match", "matches", "matching", "matched":
			return true
		case "like":
			// "look like the boom", "shaped like the boom"; not "I don't like the boom", "I'd like it shorter"
			if j > from && slices.Contains([]string{"look", "looks", "looked", "looking", "shaped", "just", "exactly",
				"more", "much", "styled", "sized", "painted", "colored", "made", "built", "similar"}, toks[j-1].raw) {
				return true
			}
		case "as":
			if j > from && toks[j-1].raw == "same" {
				return true
			}
			for b := j - 2; b >= from && b >= j-3; b-- {
				if toks[b].raw == "as" {
					return true // "as long as"
				}
			}
		}
	}
	return false
}

// vmcCmpDefinite are the words before a part's kind that point at one that's there ("the section", "its heading").
var vmcCmpDefinite = map[string]bool{"the": true, "this": true, "that": true, "these": true, "those": true,
	"its": true, "their": true, "his": true, "her": true, "my": true, "our": true, "your": true}

// vmcCmpAddRe is a verb that asks for something new ("add a section", "insert a heading", "create a footer"). Not
// its past ("I added a beacon", a model's "Added a beacon"): that says the thing is there.
var vmcCmpAddRe = regexp.MustCompile(`^(?:add|adds|adding|insert|inserts|inserting|create|creates|creating|append|appends|appending|introduce|introduces|introducing)$`)

// vmcCmpPlaceWords say where something goes beside another ("under the coffees", "next to the logo").
var vmcCmpPlaceWords = map[string]bool{"under": true, "underneath": true, "below": true, "beneath": true, "above": true,
	"over": true, "after": true, "before": true, "beside": true, "between": true, "next": true, "behind": true}

// vmcCmpNewThing says whether token i, a part's kind, names something the words ask to add: an add verb, "a new"
// or "another" before it, in its clause or one it's listed after ("add a section and a footer"), and no word
// between them that points at one that's there ("the", "its"…). "Add a testimonials section" asks for a section
// to be made, not about the page's sections; "add a heading to the pricing section" asks about the pricing
// section, and "the new section" about the one there.
func vmcCmpNewThing(toks []vmcCmpToken, i int) bool {
	for j := i - 1; j >= 0; j-- {
		switch t := toks[j]; {
		case t.sep && !t.join, vmcCmpDefinite[t.raw]:
			return false
		case vmcCmpAddRe.MatchString(t.raw), t.raw == "another",
			t.raw == "new" && j > 0 && (toks[j-1].raw == "a" || toks[j-1].raw == "an"):
			return true
		}
	}
	return false
}

// vmcCmpWhereNew says whether token k names where something new is to go: after a word for a place, after a kind
// the words ask to add (newAt), in a clause or a list ("add a testimonials section under the coffees"). It's
// where the new one goes, not what's to change, as the boom is the measure in "make the arm as long as the boom".
func vmcCmpWhereNew(toks []vmcCmpToken, newAt []bool, k int) bool {
	place := false
	for j := k - 1; j >= 0; j-- {
		switch t := toks[j]; {
		case t.sep && !t.join:
			return false
		case newAt[j]:
			return place
		case vmcCmpPlaceWords[t.raw]:
			place = true
		}
	}
	return false
}

// vmcCmpAsName says whether token i, a colour or a look, is said as a part's name: before a word that isn't one
// ("the gold plan", "the Silver card", "the gold one"), or written with a capital not starting a sentence ("make
// the Gold bigger"). "A dark espresso brown" and "make the heading dark red" say how something's to look.
func vmcCmpAsName(toks []vmcCmpToken, i int) bool {
	if j := i + 1; j < len(toks) && !toks[j].sep && (toks[j].raw == "one" || toks[j].raw == "ones" || !toks[j].stop && !toks[j].look) {
		return true
	}
	return toks[i].capital && i > 0 && !(toks[i-1].sep && strings.ContainsAny(toks[i-1].raw, ".!?\n"))
}

// vmcCmpTitled gives each word the page landmarks it's the name of (indexes in names): the one word of a
// landmark's title (vmcCmpTitleWords), or the one word of a short title that its fellows' titles don't have (the
// landmarks named as it is but for the titles their steps carry: "article(Gold plan)" among "article(Silver plan)"
// and "article(Bronze plan)" is gold). "Ember Dark" among Oaklight and Midday Reserve has two such words: it's
// named by neither alone.
func vmcCmpTitled(names []vmcCmpNameWords, byName map[string]VMCPart) map[string][]int {
	titles := make([][]string, len(names))
	fellows := map[string]map[string]int{} // a landmark's name without its titles, to how many titles hold each word
	for i, n := range names {
		p := byName[n.part]
		if !n.page || !vmcCmpIsLandmark(p) {
			continue
		}
		titles[i] = vmcCmpTitleWords(p)
		key := vmcCmpUntitled(n.part)
		if fellows[key] == nil {
			fellows[key] = map[string]int{}
		}
		for _, w := range titles[i] {
			fellows[key][w]++
		}
	}
	out := map[string][]int{}
	for i, ws := range titles {
		if len(ws) == 1 {
			out[ws[0]] = vmcCmpAddIndex(out[ws[0]], i)
			continue
		}
		var own []string
		for _, w := range ws {
			if fellows[vmcCmpUntitled(names[i].part)][w] == 1 {
				own = append(own, w)
			}
		}
		if len(own) == 1 && len(own) < len(ws) {
			out[own[0]] = vmcCmpAddIndex(out[own[0]], i)
		}
	}
	return out
}

// vmcCmpTitleWords are a page landmark's title as words: the one its name's last step carries (its heading's
// words, "article(Gold)"), else its own words when they're short (a heading's or a button's), at most three,
// common words left out; none for a longer one.
func vmcCmpTitleWords(p VMCPart) []string {
	segs := vmcCmpSelectorSegments(p.Name)
	if len(segs) == 0 {
		return nil
	}
	title, ok := vmcCmpSegmentLabel(segs[len(segs)-1])
	if !ok {
		title = p.Text
	}
	var out []string
	for _, raw := range vmcCmpSplitName(title) {
		if w, _ := vmcCmpSingular(raw); !vmcCmpStopWords[w] && !vmcCmpHasWord(out, w) {
			out = append(out, w)
		}
	}
	if len(out) > 3 {
		return nil
	}
	return out
}

// vmcCmpSegmentLabel is the title a step of a landmark's name carries, the words in brackets right after its tag
// ("article(Gold plan)", "a(Learn more, 2)": Learn more), and whether it has one (":nth-of-type(2)" isn't one).
func vmcCmpSegmentLabel(seg string) (string, bool) {
	i := 0
	for i < len(seg) && (seg[i] >= 'a' && seg[i] <= 'z' || seg[i] >= 'A' && seg[i] <= 'Z' || seg[i] >= '0' && seg[i] <= '9' || seg[i] == '-') {
		i++
	}
	if i == 0 || i >= len(seg) || seg[i] != '(' || !strings.HasSuffix(seg, ")") {
		return "", false
	}
	label := seg[i+1 : len(seg)-1]
	if k := strings.LastIndex(label, ", "); k >= 0 && strings.Trim(label[k+2:], "0123456789") == "" {
		label = label[:k] // its place among those of the same words
	}
	return label, true
}

// vmcCmpUntitled is a landmark's name without the titles its steps carry: what its fellows' names have in common
// ("section#pricing > div > article(Gold) > h3" is "section#pricing > div > article > h3").
func vmcCmpUntitled(name string) string {
	segs := vmcCmpSelectorSegments(name)
	for i, seg := range segs {
		if _, ok := vmcCmpSegmentLabel(seg); ok {
			segs[i] = seg[:strings.IndexByte(seg, '(')]
		}
	}
	return strings.Join(segs, " > ")
}

// vmcCmpPrevWord is the token before i in its clause, -1 at a break.
func vmcCmpPrevWord(toks []vmcCmpToken, i int) int {
	if j := i - 1; j >= 0 && !toks[j].sep {
		return j
	}
	return -1
}

// vmcCmpPlainWord says a name is one plain word: letters only, at most its first one a capital.
func vmcCmpPlainWord(name string) bool {
	for i, r := range name {
		if !unicode.IsLetter(r) || i > 0 && unicode.IsUpper(r) {
			return false
		}
	}
	return name != ""
}

func vmcCmpAddIndex(xs []int, i int) []int {
	for _, x := range xs {
		if x == i {
			return xs
		}
	}
	return append(xs, i)
}

func vmcCmpHasWord(ws []string, w string) bool {
	for _, x := range ws {
		if x == w {
			return true
		}
	}
	return false
}

// vmcCmpNarrow keeps the candidates the words around a mention tell apart: those with the most of their own words,
// sides and surroundings among them, and none whose side the words contradict (the left door isn't Door_R).
// narrowed is how much the words told them apart; full says one had all its words there.
func vmcCmpNarrow(names []vmcCmpNameWords, cands []int, words map[string]bool) (picked []int, narrowed int, full bool) {
	bestScore := -1
	scores := map[int]int{}
	for _, c := range cands {
		n := names[c]
		// The words name the other side of a line this part has a side on, and not its own: not this one ("the
		// left door" isn't Door_R; "the left and right tracks" are both).
		contradicted := false
		for _, s := range []string{"left", "right", "front", "back"} {
			if words[s] && vmcCmpHasWord(n.sides, vmcCmpOppositeSide(s)) && !words[vmcCmpOppositeSide(s)] {
				contradicted = true
			}
		}
		if contradicted {
			continue
		}
		score := 0
		for _, m := range n.mods {
			if words[m] {
				score += 2
			}
		}
		for _, s := range n.sides {
			if words[s] {
				score += 2
			}
		}
		for _, m := range n.context {
			if words[m] {
				score++
			}
		}
		scores[c] = score
		bestScore = max(bestScore, score)
	}
	for _, c := range cands {
		if s, ok := scores[c]; ok && s == bestScore {
			picked = append(picked, c)
		}
	}
	if bestScore <= 0 {
		return picked, 0, false
	}
	for _, c := range picked {
		n := names[c]
		all := len(n.mods)+len(n.sides) > 0
		for _, m := range n.mods {
			all = all && words[m]
		}
		for _, s := range n.sides {
			all = all && words[s]
		}
		full = full || all
	}
	return picked, bestScore, full
}

func vmcCmpOppositeSide(s string) string {
	return map[string]string{"left": "right", "right": "left", "front": "back", "back": "front"}[s]
}

func vmcCmpIsSide(w string) bool { return w == "left" || w == "right" || w == "front" || w == "back" }

// vmcCmpAround is the words near a mention that can tell its parts apart: up to three words before it and four
// after it, in the same clause, not past another part's main word. A list of sides ("the left and right
// tracks") counts as one clause, and "its" or "their" right before it brings the part mentioned before ("the
// boom and its ram"). After a part's kind (looksAfter false), a colour or a look says how it's to look ("make
// the button red"), not which one; after one of a part's other words it may be the rest of its name ("Ember
// Dark").
func vmcCmpAround(toks []vmcCmpToken, i int, isMain func(int) bool, looksAfter bool) []int {
	var out []int
	n := 0
	for j := i - 1; j >= 0 && n < 3; j-- {
		t := toks[j]
		if len(out) == 0 && (t.raw == "its" || t.raw == "their") {
			for k := j - 1; k >= 0; k-- {
				if isMain(k) {
					out = append(out, k)
					break
				}
			}
			break
		}
		if t.sep {
			if t.join && j > 0 && vmcCmpIsSide(toks[j-1].w) && len(out) > 0 && vmcCmpIsSide(toks[out[len(out)-1]].w) {
				continue // "left and right"
			}
			break
		}
		if t.stop {
			continue
		}
		if isMain(j) {
			break
		}
		out = append(out, j)
		n++
	}
	n = 0
	for j := i + 1; j < len(toks) && n < 4; j++ {
		t := toks[j]
		if t.sep {
			break
		}
		if t.stop || t.look && !looksAfter {
			continue
		}
		if isMain(j) {
			break
		}
		out = append(out, j)
		n++
	}
	return out
}

// vmcCmpNextWord is the next token after i that's a word (not a stop word), or -1 at a break.
func vmcCmpNextWord(toks []vmcCmpToken, i int) int {
	for j := i + 1; j < len(toks); j++ {
		if toks[j].sep {
			return -1
		}
		if !toks[j].stop {
			return j
		}
	}
	return -1
}

// vmcNamesWord says whether words holds name as a whole word.
func vmcNamesWord(words, name string) bool { return vmcCmpWholeWord(words, name) >= 0 }

// vmcCmpWholeWord is where name is in s as a whole word (letters, digits and underscores around it would make it
// part of another), or -1.
func vmcCmpWholeWord(s, name string) int {
	if name == "" {
		return -1
	}
	for i := 0; i <= len(s); {
		j := strings.Index(s[i:], name)
		if j < 0 {
			return -1
		}
		j += i
		k := j + len(name)
		if (j == 0 || !vmcWordByte(s[j-1])) && (k == len(s) || !vmcWordByte(s[k])) {
			return j
		}
		i = j + 1
	}
	return -1
}

func vmcWordByte(c byte) bool {
	return c == '_' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}

// ---------- the person's words as tokens ----------

type vmcCmpToken struct {
	w      string // lower case, singular, a side made plain
	raw    string // lower case, as written
	plural bool
	at     int  // where it starts in the words
	sep    bool // a break between clauses (punctuation, "and", "but"…)
	join   bool // a break a list goes on across ("and", "or", a comma)
	stop   bool // never names anything
	praise bool // "right" that says a part is as wanted ("it's right", "the right length")
	// look: a colour or how one looks ("brown", "dark", "espresso" in "a dark espresso brown"), which says what a
	// part is to look like, not which part: it names a part only as one's own name ("the light", the lamp; "the
	// Gold plan" on a page whose cards are Gold, Silver and Bronze).
	look    bool
	poss    bool // written as a possessive ("the scene's")
	capital bool // written with a capital ("the Gold plan")
}

// vmcCmpStopWords never name a part, whatever the parts are called.
var vmcCmpStopWords = map[string]bool{}

func init() {
	for _, w := range strings.Fields(`a an the it its this that these those them they their there here
		i me my we our you your he she his her him
		make made makes making part piece bit little lot more less too very so much many some any all both each
		every one other another same is are was were be been being am do does did done have has had get got
		should would could can will shall may might must please just also still again now then than not no
		yes of on in at to for from by with without into onto over under up down out off about as like look
		looks looking way wrong correct thing stuff kind sort what which where when how why who
		move moved moving turn turned turning rotate rotated fix fixed change changed set put add added remove
		removed keep kept need needs want wants see show shows use used try tried seem seems face faces facing
		long longer short shorter big bigger small smaller wide wider narrow narrower tall taller thick thicker
		thin thinner huge tiny size sized length width height color angle bigger closer further`) {
		vmcCmpStopWords[w] = true
	}
}

// vmcCmpStopPhrases are words that mean nothing about a part together ("a bit", "the wrong side").
var vmcCmpStopPhrases = [][]string{
	{"a", "bit"}, {"a", "little"}, {"a", "lot"}, {"wrong", "way"}, {"right", "way"}, {"other", "way"},
	{"wrong", "side"}, {"other", "side"}, {"both", "side"}, {"each", "side"}, {"one", "side"}, {"this", "side"},
	{"that", "side"}, {"in", "front"}, {"on", "top"}, {"stick", "out"}, {"sticks", "out"}, {"sticking", "out"},
	{"keep", "track"}, {"right", "now"}, {"right", "after"}, {"right", "before"}, {"all", "right"},
	{"looks", "right"}, {"look", "right"}, {"is", "right"}, {"isn't", "right"}, {"not", "right"},
}

// vmcCmpHueWords are colours by name, and vmcCmpToneWords how light, deep or shiny a colour or a surface is (as a
// person's words read them: singular, "grey" spelled gray). A request uses them for what a part is to look
// like: "make the hero a dark espresso brown" asks nothing of a coffee called Ember Dark.
var vmcCmpHueWords, vmcCmpToneWords = map[string]bool{}, map[string]bool{}

func init() {
	for _, w := range strings.Fields(`red orange yellow green blue purple violet pink brown black white gray beige tan
		ivory cream gold golden silver bronze copper navy teal cyan turquoise aqua magenta maroon olive lime crimson
		scarlet amber coral peach salmon charcoal khaki mustard lavender lilac indigo burgundy rust ochre sepia mauve
		taupe`) {
		vmcCmpHueWords[w] = true
	}
	for _, w := range strings.Fields(`dark darker darkest light lighter lightest bright brighter brightest pale paler
		palest deep deeper deepest vivid muted dull duller warm warmer warmest cool cooler coolest soft softer bold
		bolder faded pastel neon matte glossy shiny transparent translucent opaque saturated desaturated`) {
		vmcCmpToneWords[w] = true
	}
}

// vmcCmpColourStarts are the words a colour's name can follow, so the words between make up the colour ("a dark
// espresso brown", "an espresso brown", "paint it espresso brown").
var vmcCmpColourStarts = map[string]bool{"a": true, "an": true, "in": true, "into": true, "to": true, "it": true, "them": true}

var (
	vmcCmpPossessiveRe = regexp.MustCompile(`(\w)['’]s\b`)     // "door's" is door
	vmcCmpPluralPossRe = regexp.MustCompile(`(\w)s['’](\W|$)`) // "doors'" is doors
)

// vmcCmpIsRe finds "'s" that's "is" before what a part is said to be ("the boom's fine", "it's too long"), so
// it isn't read as a possessive ("the boom's arm") and the clause keeps its verb.
var vmcCmpIsRe = regexp.MustCompile(`(?i)\b(it|that|this|what|there|here|he|she|who|where|everything|nothing|\w+)['’]s(\s+(?:fine|good|great|perfect|right|correct|ok|okay|nice|better|excellent|awesome|lovely|spot|fixed|too|so|very|not|still|now|really|way|much|quite|just|exactly|all|almost|nearly|a|wrong|off|missing|broken|on|in|at|the|getting|looking|been)\b)`)

// vmcCmpPrepWords is a person's words as the tokens read them: "'s" that's "is" written out, and possessives
// dropped ("door's" is door, "doors'" doors), each marked by vmcCmpPossMark after it, which no word holds.
func vmcCmpPrepWords(s string) string {
	s = vmcCmpIsRe.ReplaceAllString(s, "$1 is$2")
	s = vmcCmpPossessiveRe.ReplaceAllString(s, "$1"+vmcCmpPossMark)
	return vmcCmpPluralPossRe.ReplaceAllString(s, "${1}s"+vmcCmpPossMark+"$2")
}

// vmcCmpPossMark marks where a possessive's "'s" was.
const vmcCmpPossMark = "\x01"

// vmcCmpWordTokens splits a person's words into tokens: words (lower case, singular, sides made plain: rear is
// back, L is left) and the breaks between clauses (their raw is the break: a mark, "and", "but").
func vmcCmpWordTokens(s string) []vmcCmpToken {
	s = vmcCmpPrepWords(s)
	var out []vmcCmpToken
	start := -1
	flush := func(end int) {
		if start < 0 {
			return
		}
		raw := strings.ToLower(s[start:end])
		w, plural := vmcCmpSingular(raw)
		t := vmcCmpToken{w: vmcCmpPersonSide(w), raw: raw, plural: plural, at: start,
			poss: strings.HasPrefix(s[end:], vmcCmpPossMark)}
		for _, r := range s[start:end] {
			t.capital = unicode.IsUpper(r)
			break
		}
		switch raw {
		case "and", "or":
			t.sep, t.join = true, true
		case "but", "then", "because", "while", "plus", "although", "though", "since", "instead":
			t.sep = true
		}
		if vmcCmpStopWords[raw] || vmcCmpStopWords[w] {
			t.stop = true
		}
		out = append(out, t)
		start = -1
	}
	for i, r := range s {
		switch {
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			if start < 0 {
				start = i
			}
		case (r == '\'' || r == '’') && start >= 0:
			// inside a word ("don't")
		default:
			flush(i)
			switch r {
			case ',', '&', '/':
				out = append(out, vmcCmpToken{sep: true, join: true, at: i, raw: string(r)})
			case '.', ';', ':', '!', '?', '(', ')', '[', ']', '—', '–', '\n':
				out = append(out, vmcCmpToken{sep: true, at: i, raw: string(r)})
			}
		}
	}
	flush(len(s))
	for i := range out {
		for _, ph := range vmcCmpStopPhrases {
			if i+len(ph) > len(out) {
				continue
			}
			ok := true
			for k, w := range ph {
				if t := out[i+k]; t.sep || t.raw != w && t.w != w {
					ok = false
					break
				}
			}
			if ok {
				for k := range ph {
					out[i+k].stop = true
				}
			}
		}
	}
	// "Right" that means correct or a direction, not a side: "make the tracks the right width", "get the windows
	// right", "the boom is right", "turn it to the right". It's a side only before what it's the side of ("the
	// right track", "the right one").
	for i := range out {
		if out[i].raw != "right" || out[i].sep {
			continue
		}
		next := ""
		if i+1 < len(out) && !out[i+1].sep {
			next = out[i+1].w
		}
		prev := ""
		if i > 0 && !out[i-1].sep {
			prev = out[i-1].raw
		}
		says := vmcCmpLinking[prev] || prev == "just" || prev == "exactly" || prev == "quite" || prev == "perfectly"
		if next == "" || vmcCmpAfterRight[next] || vmcCmpMeasureWords[next] || says {
			out[i].w, out[i].stop = "correct", true
		}
		// It praises only where it says what a part is ("is right", "the right length"), not where it says
		// which way ("on the right").
		out[i].praise = says || vmcCmpMeasureWords[next]
	}
	// Colours and looks: a colour by name, how light or deep it is, and the words that make up one colour with
	// them: up to two words before a colour's name, after a look word or a word a colour follows ("a dark
	// espresso brown", "an espresso brown"), not after "the" ("the coffee card brown": the card is a part).
	for i := range out {
		out[i].look = !out[i].sep && (vmcCmpHueWords[out[i].w] || vmcCmpToneWords[out[i].w])
	}
	for i := range out {
		if out[i].sep || !vmcCmpHueWords[out[i].w] {
			continue
		}
		j, run := i-1, []int(nil)
		for j >= 0 && !out[j].sep && !out[j].look && !out[j].stop && len(run) < 2 {
			run = append(run, j)
			j--
		}
		if len(run) > 0 && j >= 0 && !out[j].sep && (out[j].look || vmcCmpColourStarts[out[j].raw]) {
			for _, k := range run {
				out[k].look = true
			}
		}
	}
	return out
}

// vmcCmpMeasureWords are what "the right ..." can be besides a side: "the right width" is the correct one.
var vmcCmpMeasureWords = map[string]bool{"width": true, "length": true, "height": true, "size": true, "depth": true,
	"angle": true, "place": true, "position": true, "spot": true, "shape": true, "color": true, "amount": true,
	"distance": true, "scale": true, "proportion": true, "thickness": true, "way": true, "direction": true,
	"height,": true, "radius": true, "curve": true, "tilt": true, "offset": true, "gap": true, "spacing": true}

// vmcCmpAfterRight are words after "right" that leave it at the end of what's said ("it's right now").
var vmcCmpAfterRight = map[string]bool{"now": true, "again": true, "too": true, "enough": true, "yet": true,
	"though": true, "anyway": true, "here": true, "there": true, "away": true}

// vmcCmpLinking are the verbs that say what a part is ("the boom is right", "the windows look fine").
var vmcCmpLinking = map[string]bool{"is": true, "are": true, "was": true, "were": true, "be": true, "been": true,
	"looks": true, "look": true, "looked": true, "looking": true, "seems": true, "seem": true, "seemed": true,
	"feels": true, "feel": true, "sits": true, "sit": true, "stands": true, "stand": true, "isn't": true,
	"aren't": true, "remains": true, "remain": true, "stays": true, "stay": true}

// ---------- what each clause of a request does ----------

const (
	vmcPolAsk  = iota // the clause asks for a change, or says what's wrong: what it names is asked about
	vmcPolKeep        // the clause keeps or praises what it names
)

// vmcCmpClause is a clause of a person's words: its tokens [from, to), the break before it, and what it does.
type vmcCmpClause struct {
	from, to int
	after    string // the break before it: "" at the start, "join" (and, or, a comma), "but" (but, though, although), "stop"
	pol      int
	lead     int  // vmcPolAsk or vmcPolKeep from its first verb ("make", "don't"), -1 when it has none (a statement)
	content  bool // it says more than "ok, thanks"
	little   bool // it's only little words ("too", "as well", "thanks"): it names and asks nothing
	pronoun  bool // it speaks of a part named before ("make it longer")
	question bool
}

// vmcCmpClauses splits tokens into clauses and reads what each does by itself: its first verb (a change asks:
// "make", "fix", "move"; a prohibition keeps: "don't", "never", "leave", "keep"), else whether it praises
// what it's about without a "not" ("is fine", "looks right") or keeps it ("alone", "as it is", "stays"),
// else it asks (a complaint, or a part named with nothing said of it).
func vmcCmpClauses(toks []vmcCmpToken) []vmcCmpClause {
	var out []vmcCmpClause
	after := ""
	from := 0
	end := func(to int) {
		c := vmcCmpClause{from: from, to: to, after: after, lead: -1}
		if to > from {
			out = append(out, vmcCmpReadClause(toks, c))
		}
	}
	for i, t := range toks {
		if !t.sep {
			continue
		}
		end(i)
		switch {
		case t.raw == "but" || t.raw == "though" || t.raw == "although":
			after = "but"
		case t.join:
			// "and" after a full stop or a "but" keeps that break (". And the arm"); else it's a list's
			if i > from || after != "stop" && after != "but" {
				after = "join"
			}
		default:
			after = "stop"
		}
		if t.raw == "?" && len(out) > 0 && out[len(out)-1].to == i {
			out[len(out)-1].question = true
			out[len(out)-1] = vmcCmpReadClause(toks, out[len(out)-1])
		}
		from = i + 1
	}
	end(len(toks))
	return out
}

// vmcCmpLeadFillers are words a clause can start with before its verb ("please just keep…", "could you
// leave…", "ok make…").
var vmcCmpLeadFillers = map[string]bool{"please": true, "pls": true, "plz": true, "just": true, "also": true,
	"now": true, "then": true, "so": true, "ok": true, "okay": true, "alright": true, "oh": true, "hmm": true,
	"hm": true, "well": true, "yes": true, "yeah": true, "yep": true, "hey": true, "can": true, "could": true,
	"would": true, "will": true, "you": true, "u": true, "i": true, "we": true, "i'd": true, "i'll": true,
	"we'd": true, "we'll": true, "you'd": true, "you'll": true, "let's": true, "lets": true, "let": true,
	"us": true, "me": true, "maybe": true, "perhaps": true, "try": true, "to": true, "kindly": true,
	"should": true, "must": true, "need": true, "needs": true, "have": true, "gonna": true, "want": true,
	"wanna": true, "actually": true, "really": true, "definitely": true, "probably": true, "honestly": true,
	"again": true, "first": true, "next": true, "finally": true, "and": true}

// vmcCmpContentFillers say nothing by themselves: a clause of only these isn't a request.
var vmcCmpContentFillers = map[string]bool{"thanks": true, "thank": true, "thx": true, "ty": true, "cool": true,
	"much": true, "lot": true, "very": true, "the": true, "a": true, "an": true, "it": true, "this": true,
	"that": true, "bit": true, "little": true}

// vmcCmpKeepLead reads a clause's first verb as a prohibition or a keep: "don't (touch)", "never", "leave the
// boom", "keep it", "stop changing", "avoid". k is the token after it.
func vmcCmpKeepLead(toks []vmcCmpToken, i int) bool {
	t := toks[i]
	next := func(k int) string {
		for j := k; j < len(toks) && !toks[j].sep; j++ {
			return toks[j].raw
		}
		return ""
	}
	switch t.raw {
	case "don't", "dont", "never", "avoid", "stop", "quit":
		switch next(i + 1) {
		case "like", "love", "think", "see", "get", "understand", "know", "care", "want", "need":
			// "I don't like the boom": a complaint. ("don't need to touch it" is kept below.)
			if n := next(i + 1); n == "need" || n == "want" {
				return vmcCmpLeadNeedKeeps(toks, i+2)
			}
			return false
		}
		return true
	case "do":
		return next(i+1) == "not" && !slices.Contains([]string{"like", "love", "think", "see", "get", "understand", "know", "care"}, next(i+2))
	case "not", "no":
		// "not the boom", "no changes to the boom", "no need to touch it"
		return t.raw == "not" || next(i+1) == "need" || next(i+1) == "changes" || next(i+1) == "change" || next(i+1) == "more"
	case "leave":
		switch next(i + 1) {
		case "room", "space", "a", "an", "some", "more", "less", "enough", "gap", "gaps":
			return false // "leave room for the bucket": a change
		}
		return true
	case "keep", "keeps", "preserve", "retain", "hold":
		return !strings.HasSuffix(next(i+1), "ing") // "keep going", "keep making it longer": a change
	}
	return false
}

// vmcCmpLeadNeedKeeps: after "don't need" / "don't want", a change ("to touch it", "it changed") is kept.
func vmcCmpLeadNeedKeeps(toks []vmcCmpToken, k int) bool {
	for j := k; j < len(toks) && !toks[j].sep && j < k+3; j++ {
		if vmcCmpChangeVerbRe.MatchString(toks[j].raw) || toks[j].raw == "touch" || toks[j].raw == "touched" {
			return true
		}
	}
	return false
}

// vmcCmpChangeVerbRe is a verb that asks for a change when a clause starts with it ("make", "fix", "move",
// "put it back") or says one was made (a model's note: "moved", "fixed").
var vmcCmpChangeVerbRe = regexp.MustCompile(`(?i)^(?:mov|rotat|turn|flip|mirror|resiz|scal|shorten|lengthen|extend|widen|narrow|thicken|thinn|rais|lower|lift|drop|shift|nudg|offset|align|cent(?:er|re)|fix|chang|adjust|tweak|set|made|make|mak|increas|decreas|reduc|enlarg|shrank|shrunk|shrink|grew|grow|add|remov|delet|renam|recolo|repaint|paint|colou?r|retextur|reshap|rebuil|replac|swap|bevel|smooth|subdivid|extrud|cut|trim|split|join|merg|put|plac|position|angl|tilt|spun|spin|flatten|round|sharpen|straighten|bent|bend|open|clos|hid|show|unhid|built|build|correct|redid|redo|rework|updat|get|got|bring|push|pull|use|give|match|copy|duplicat|darken|lighten|brighten|restor|revert|undo|return|rewrit|writ|reword|restyl|styl|doubl|halv|invert|revers|curv|connect|separat|attach|detach|fill|clean|simplif|tidy|thin|touch|mov)\w*$`)

// vmcCmpPraiseWords say a part is as the person wants it ("the boom is fine", "looks great").
var vmcCmpPraiseWords = map[string]bool{"fine": true, "good": true, "great": true, "perfect": true, "correct": true,
	"ok": true, "okay": true, "nice": true, "better": true, "excellent": true, "awesome": true, "lovely": true,
	"spot": true, "happy": true, "nailed": true, "beautiful": true, "amazing": true, "brilliant": true,
	"superb": true, "neat": true, "fixed": true, "right": true, "perfectly": true}

// vmcCmpNotWords turn praise round ("isn't right", "not quite good", "almost perfect").
var vmcCmpNotWords = map[string]bool{"not": true, "never": true, "no": true, "nothing": true, "hardly": true,
	"barely": true, "almost": true, "nearly": true, "far": true, "less": true, "isn't": true, "aren't": true,
	"wasn't": true, "weren't": true, "doesn't": true, "don't": true, "didn't": true, "won't": true, "can't": true,
	"cannot": true, "hasn't": true, "haven't": true, "shouldn't": true, "dont": true, "doesnt": true, "isnt": true,
	"arent": true}

// vmcCmpComplaintWords say something's wrong, whatever else the clause says ("the boom stays too long").
var vmcCmpComplaintWords = map[string]bool{"too": true, "wrong": true, "missing": true, "broken": true, "bad": true,
	"ugly": true, "weird": true, "odd": true, "strange": true, "off": true, "worse": true, "wonky": true,
	"crooked": true, "floating": true}

// vmcCmpKeepWords keep what a clause names wherever they are in it ("the boom alone", "the tracks stay").
var vmcCmpKeepWords = map[string]bool{"alone": true, "untouched": true, "unchanged": true, "stay": true, "stays": true,
	"stayed": true, "remain": true, "remains": true, "intact": true, "keep": true, "keeps": true}

// vmcCmpReadClause reads what a clause does by itself.
func vmcCmpReadClause(toks []vmcCmpToken, c vmcCmpClause) vmcCmpClause {
	c.pol, c.lead, c.content, c.pronoun, c.little = vmcPolAsk, -1, false, false, true
	lead := -1
	for k := c.from; k < c.to; k++ {
		t := toks[k]
		if !vmcCmpLeadFillers[t.raw] && !vmcCmpContentFillers[t.raw] {
			c.content = true
			c.little = c.little && vmcCmpListFillers[t.raw]
		}
		switch t.raw {
		case "it", "them", "they", "its", "their", "theirs":
			c.pronoun = true
		}
		if lead < 0 && !vmcCmpLeadFillers[t.raw] {
			lead = k
		}
	}
	if lead >= 0 && (toks[lead].raw == "keep" || toks[lead].raw == "keeps") && lead+1 < c.to && strings.HasSuffix(toks[lead+1].raw, "ing") {
		lead++ // "keep making it longer": the change is the verb after it
	}
	if lead >= 0 {
		switch {
		case vmcCmpKeepLead(toks, lead):
			c.lead, c.pol = vmcPolKeep, vmcPolKeep
			return c
		case vmcCmpChangeVerbRe.MatchString(toks[lead].raw):
			c.lead, c.pol = vmcPolAsk, vmcPolAsk
			return c
		}
	}
	if c.question {
		return c // a question isn't praise: "does the boom look right?"
	}
	praised, kept, complaint, negated := false, false, false, false
	for k := c.from; k < c.to; k++ {
		t := toks[k]
		switch {
		case vmcCmpNotWords[t.raw]:
			// "the boom doesn't need changing": a keep, not a complaint. ("The tracks don't touch the ground" is.)
			if j := k + 1; j < c.to && (toks[j].raw == "need" || toks[j].raw == "have") && vmcCmpLeadNeedKeeps(toks, j+1) {
				kept = true
				continue
			}
			negated = true
		case vmcCmpComplaintWords[t.raw]:
			if t.raw == "too" && (k+1 >= c.to || vmcCmpLeadFillers[toks[k+1].raw] || vmcCmpContentFillers[toks[k+1].raw]) {
				continue // "the header is fine too": also, not too much
			}
			complaint = true
		case vmcCmpKeepWords[t.raw]:
			kept = true
		case vmcCmpPraiseWords[t.raw] && !negated:
			if t.raw == "right" && !t.praise {
				continue // a side ("the right track") or a direction ("on the right")
			}
			if t.raw == "fine" && k+1 < c.to && toks[k+1].raw == "tune" {
				continue // "fine-tune"
			}
			praised = true
		}
	}
	if kept && !complaint && !negated || kept && c.lead == vmcPolKeep {
		c.pol = vmcPolKeep
	}
	// "as it is", "as they are", "as is"
	for k := c.from; k+1 < c.to; k++ {
		if toks[k].raw == "as" && (toks[k+1].raw == "is" || k+2 < c.to && (toks[k+1].raw == "it" && toks[k+2].raw == "is" || toks[k+1].raw == "they" && toks[k+2].raw == "are")) {
			if !complaint {
				c.pol = vmcPolKeep
			}
		}
	}
	if praised && !complaint && !negated {
		c.pol = vmcPolKeep
	}
	return c
}

// vmcCmpListFillers are the little words of a list of parts ("the boom and the bucket too"): a clause of only
// these and part words takes what it does from the clause it's listed with.
var vmcCmpListFillers = map[string]bool{"the": true, "a": true, "an": true, "its": true, "their": true, "his": true,
	"her": true, "this": true, "that": true, "these": true, "those": true, "too": true, "either": true,
	"also": true, "both": true, "all": true, "as": true, "well": true, "of": true, "on": true, "in": true,
	"at": true, "with": true, "for": true, "neither": true, "nor": true, "so": true}

// vmcCmpSettlePolarity decides what each clause does, given the parts each names (partsIn) and which tokens are
// part words (partTok): a clause of only part words ("the bucket") takes its polarity from the clause it's
// listed with (the one after it when that says what they are, "the boom and the arm look great"; else the one
// before, "don't touch the boom or the bucket"); and a clause that asks for something without naming a part,
// after "but" or speaking of "it" ("the boom looks great but it's too thin", "...make it darker"), asks about
// the parts the clause before it named.
func vmcCmpSettlePolarity(toks []vmcCmpToken, clauses []vmcCmpClause, partsIn [][]string, partTok []bool) []int {
	n := len(clauses)
	pol := make([]int, n)
	group := make([]int, n) // the clause whose polarity each takes
	pure := make([]bool, n)
	for i, c := range clauses {
		pol[i], group[i] = c.pol, i
		if len(partsIn[i]) == 0 || c.lead >= 0 || c.question {
			continue
		}
		pure[i] = true
		for k := c.from; k < c.to; k++ {
			t := toks[k]
			if !partTok[k] && !vmcCmpListFillers[t.raw] && strings.IndexFunc(t.raw, func(r rune) bool { return !unicode.IsDigit(r) }) >= 0 {
				pure[i] = false
				break
			}
		}
	}
	// A clause of only little words names nothing and says nothing ("the boom is perfect, the arm, too"): it's
	// passed over when a list looks for the clause it belongs to.
	little := make([]bool, n)
	for i, c := range clauses {
		little[i] = c.little && len(partsIn[i]) == 0
	}
	for i := range clauses {
		if !pure[i] {
			continue
		}
		// The clause it's listed with: forward through joins to one that says what they are (no verb of its own
		// first) or speaks of them ("the boom, make it shorter"); else back through joins.
		from := -1
		for j := i + 1; j < n && clauses[j].after == "join"; j++ {
			if pure[j] || little[j] {
				continue
			}
			if clauses[j].lead < 0 || clauses[j].pronoun {
				from = j
			}
			break
		}
		if from < 0 && clauses[i].after == "join" {
			for j := i - 1; j >= 0; j-- {
				if !pure[j] && !little[j] {
					if clauses[j].content {
						from = j
					}
					break
				}
				if clauses[j].after != "join" {
					break
				}
			}
		}
		if from >= 0 {
			group[i] = from
		}
	}
	for i := range clauses {
		pol[i] = clauses[group[i]].pol
	}
	// "…but it's too thin", "…make it darker": the parts before are asked about after all.
	for i, c := range clauses {
		if pol[i] != vmcPolAsk || !c.content || c.little || len(partsIn[i]) > 0 || !(c.after == "but" || c.pronoun) {
			continue
		}
		for j := i - 1; j >= 0; j-- {
			if len(partsIn[j]) == 0 {
				continue
			}
			if pol[j] == vmcPolKeep {
				g := group[j]
				for k := range clauses {
					if group[k] == g {
						pol[k] = vmcPolAsk
					}
				}
			}
			break
		}
	}
	return pol
}

// vmcCmpPersonSide makes a person's side words plain: rear is back, L and LH are left.
func vmcCmpPersonSide(w string) string {
	switch w {
	case "l", "lh", "lt":
		return "left"
	case "r", "rh", "rt":
		return "right"
	case "rear", "rr":
		return "back"
	case "fr", "ft":
		return "front"
	}
	return w
}

// vmcCmpSingular is a word in the singular, and whether it was plural ("tracks" is track, "teeth" tooth).
func vmcCmpSingular(w string) (string, bool) {
	if s, ok := vmcCmpIrregular[w]; ok {
		return s, true
	}
	if vmcCmpNotPlural[w] || len(w) <= 3 || !strings.HasSuffix(w, "s") {
		return vmcCmpSpelling(w), false
	}
	switch {
	case strings.HasSuffix(w, "ss") || strings.HasSuffix(w, "us") || strings.HasSuffix(w, "is"):
		return vmcCmpSpelling(w), false
	case strings.HasSuffix(w, "ies") && len(w) > 4:
		return vmcCmpSpelling(w[:len(w)-3] + "y"), true
	case strings.HasSuffix(w, "sses") || strings.HasSuffix(w, "ches") || strings.HasSuffix(w, "shes") ||
		strings.HasSuffix(w, "xes") || strings.HasSuffix(w, "zes"):
		return vmcCmpSpelling(w[:len(w)-2]), true
	}
	return vmcCmpSpelling(w[:len(w)-1]), true
}

var vmcCmpIrregular = map[string]string{
	"teeth": "tooth", "feet": "foot", "men": "man", "women": "woman", "children": "child", "mice": "mouse",
	"people": "person", "leaves": "leaf", "knives": "knife", "halves": "half", "shelves": "shelf",
	"wolves": "wolf", "calves": "calf", "lives": "life", "wives": "wife", "vertices": "vertex",
	"indices": "index", "matrices": "matrix", "radii": "radius", "glasses": "glass", "axes": "axis",
}

var vmcCmpNotPlural = map[string]bool{
	"lens": true, "canvas": true, "atlas": true, "gas": true, "chassis": true, "series": true, "physics": true,
	"news": true, "plus": true, "minus": true, "this": true, "his": true, "its": true, "yes": true,
	"does": true, "goes": true, "always": true, "perhaps": true, "across": true, "towards": true,
	"sideways": true, "afterwards": true, "has": true, "was": true, "less": true, "bus": true,
}

// vmcCmpSpelling makes British and American spellings one ("colour" and "color").
func vmcCmpSpelling(w string) string {
	switch w {
	case "colour":
		return "color"
	case "grey":
		return "gray"
	case "centre":
		return "center"
	case "tyre":
		return "tire"
	case "aluminium":
		return "aluminum"
	case "metre":
		return "meter"
	}
	return w
}

// ---------- a part's name as words ----------

// vmcCmpNameWords is what a part's name says, in a person's words.
type vmcCmpNameWords struct {
	part    string
	mains   []string // the words that name it: the last word of its name that says what it is; a landmark's kind
	mods    []string // its other words
	weak    []string // words that say little ("body", "mesh", "part")
	sides   []string // left, right, front, back
	context []string // what it hangs from or sits in: tells it apart, never names it alone
	ids     []string // a landmark's own id (section#pricing: pricing): what it's called, where its text only says it
	page    bool     // a page's landmark, not a Blender object
}

var vmcCmpGenericWords = map[string]bool{
	"body": true, "part": true, "piece": true, "mesh": true, "object": true, "obj": true, "geo": true,
	"geom": true, "geometry": true, "main": true, "assembly": true, "assy": true, "group": true, "grp": true,
	"model": true, "shape": true, "item": true, "element": true, "thing": true, "copy": true, "new": true,
	"old": true, "final": true, "tmp": true, "temp": true, "proxy": true, "dummy": true, "ref": true,
}

// vmcCmpNameSides are the side words and endings a name uses (Track_L, Door.R, Wheel_Front, Stake_Rear_Left).
var vmcCmpNameSides = map[string]string{
	"l": "left", "lh": "left", "lt": "left", "left": "left",
	"r": "right", "rh": "right", "rt": "right", "right": "right",
	"front": "front", "fr": "front", "ft": "front",
	"rear": "back", "rr": "back", "back": "back", "bk": "back",
}

// vmcCmpPartWords is a part's name as words. byName finds its parent, whose words tell it apart.
func vmcCmpPartWords(p VMCPart, byName map[string]VMCPart) vmcCmpNameWords {
	if vmcCmpIsLandmark(p) {
		return vmcCmpPageWords(p)
	}
	n := vmcCmpNameWords{part: p.Name}
	var sig []string
	for _, raw := range vmcCmpSplitName(p.Name) {
		w, _ := vmcCmpSingular(raw)
		switch {
		case vmcCmpNameSides[raw] != "":
			n.sides = append(n.sides, vmcCmpNameSides[raw])
		case vmcCmpGenericWords[w]:
			n.weak = append(n.weak, w)
		case len([]rune(w)) == 1: // "A" of Stake.A tells it apart; it doesn't say what it is
			n.mods = append(n.mods, w)
		default:
			sig = append(sig, w)
		}
	}
	switch {
	case len(sig) > 0:
		n.mains = []string{sig[len(sig)-1]}
		n.mods = append(sig[:len(sig)-1:len(sig)-1], n.mods...)
	case len(n.weak) > 0: // a part called just "Body"
		n.mains = n.weak[len(n.weak)-1:]
		n.weak = n.weak[:len(n.weak)-1]
	}
	if parent, ok := byName[p.Parent]; ok && p.Parent != p.Name {
		for _, raw := range vmcCmpSplitName(parent.Name) {
			if w, _ := vmcCmpSingular(raw); vmcCmpNameSides[raw] == "" && !vmcCmpHasWord(n.mains, w) && !vmcCmpHasWord(n.context, w) {
				n.context = append(n.context, w)
			}
		}
	}
	return n
}

// vmcCmpIsLandmark says a part is a page's landmark (its type a tag, its name a selector), not a Blender object
// (whose types are capitals: MESH, CURVE…).
func vmcCmpIsLandmark(p VMCPart) bool {
	if p.Type != "" && p.Type == strings.ToUpper(p.Type) && strings.ToLower(p.Type) != p.Type {
		return false
	}
	return strings.Contains(p.Name, ">") || p.Type != "" && vmcCmpPageTag(p.Type) != nil
}

// vmcCmpSplitName splits a name into its words, lower case, numbers left out: Boom_Body is boom, body; TrackL is
// track, l; Cab.Window.001 is cab, window; XMLParser is xml, parser.
func vmcCmpSplitName(name string) []string {
	var out []string
	rs := []rune(name)
	start := -1
	flush := func(end int) {
		if start >= 0 {
			w := strings.ToLower(string(rs[start:end]))
			if strings.IndexFunc(w, unicode.IsLetter) >= 0 {
				out = append(out, w)
			}
		}
		start = -1
	}
	for i, r := range rs {
		switch {
		case unicode.IsLetter(r):
			if start >= 0 {
				prev := rs[i-1]
				switch {
				case unicode.IsDigit(prev):
					flush(i)
				case unicode.IsLower(prev) && unicode.IsUpper(r):
					flush(i) // camelCase
				case unicode.IsUpper(prev) && unicode.IsUpper(r) && i+1 < len(rs) && unicode.IsLower(rs[i+1]):
					flush(i) // XMLParser
				}
			}
			if start < 0 {
				start = i
			}
		case unicode.IsDigit(r):
			if start >= 0 && !unicode.IsDigit(rs[i-1]) {
				flush(i)
			}
			if start < 0 {
				start = i
			}
		default:
			flush(i)
		}
	}
	flush(len(rs))
	return out
}

// vmcCmpPageTag is the words a page's tag is called by ("h2" a heading or title), nil for a tag that isn't one
// of a page's landmarks.
func vmcCmpPageTag(tag string) []string {
	switch t := strings.ToLower(tag); t {
	case "h1":
		return []string{"heading", "title", "headline", "h1"}
	case "h2", "h3", "h4", "h5", "h6":
		return []string{"heading", "title", "subheading", "headline", t}
	case "nav":
		return []string{"nav", "navigation", "menu", "navbar"}
	case "header", "footer", "section", "video", "form", "canvas":
		return []string{t}
	case "main":
		return []string{"main", "content"}
	case "article":
		return []string{"article", "post"}
	case "aside":
		return []string{"sidebar", "aside"}
	case "button":
		return []string{"button", "cta"}
	case "a":
		return []string{"link", "button", "cta"}
	case "img", "picture":
		return []string{"image", "picture", "photo", "img"}
	case "svg":
		return []string{"icon", "graphic", "logo", "svg"}
	case "input", "textarea", "select":
		return []string{"input", "field"}
	case "div", "span", "p", "ul", "ol", "li":
		return []string{t}
	}
	return nil
}

// vmcCmpPageWords is a page landmark's name as words: its kind from its tag, its own id, classes and text, and
// the words of what it sits in.
func vmcCmpPageWords(p VMCPart) vmcCmpNameWords {
	n := vmcCmpNameWords{part: p.Name}
	segs := vmcCmpSelectorSegments(p.Name)
	if len(segs) == 0 {
		return n
	}
	ownTag, ownWords := vmcCmpSegmentWords(segs[len(segs)-1])
	n.ids, n.page = ownWords, true
	tag := strings.ToLower(p.Type)
	if tag == "" {
		tag = ownTag
	}
	n.mains = append(n.mains, vmcCmpPageTag(tag)...)
	if tag == "h1" {
		n.mods = append(n.mods, "main", "top", "page")
	}
	for _, w := range ownWords {
		if !vmcCmpHasWord(n.mains, w) && !vmcCmpHasWord(n.mods, w) {
			n.mods = append(n.mods, w)
		}
	}
	textWords := 0
	for _, raw := range vmcCmpSplitName(p.Text) {
		w, _ := vmcCmpSingular(raw)
		if vmcCmpStopWords[w] || len(w) < 3 || vmcCmpHasWord(n.mods, w) || vmcCmpHasWord(n.mains, w) {
			continue
		}
		n.mods = append(n.mods, w)
		if textWords++; textWords == 8 {
			break
		}
	}
	for _, seg := range segs[:len(segs)-1] {
		t, ws := vmcCmpSegmentWords(seg)
		if label, ok := vmcCmpSegmentLabel(seg); ok {
			// The title of what it's in tells it apart too ("the gold tier's button": the button in article(Gold)).
			for _, raw := range vmcCmpSplitName(label) {
				if w, _ := vmcCmpSingular(raw); !vmcCmpStopWords[w] && len(w) >= 3 {
					ws = append(ws, w)
				}
			}
		}
		for _, w := range append(vmcCmpPageTag(t), ws...) {
			switch w {
			case "div", "span", "p", "ul", "ol", "li", "body", "html":
				continue
			}
			if !vmcCmpHasWord(n.context, w) && !vmcCmpHasWord(n.mains, w) {
				n.context = append(n.context, w)
			}
		}
	}
	if len(n.mains) == 0 && len(n.mods) > 0 { // known only by its id: that's its name
		n.mains = n.mods[len(n.mods)-1:]
		n.mods = n.mods[:len(n.mods)-1]
	}
	return n
}

// vmcCmpHeroWide: a hero is as wide as the page, at least this share of its widest landmark.
const vmcCmpHeroWide = 0.9

// vmcCmpCallHero gives a page's hero (vmcCmpHeroes) the word a person calls it by, as if that were its id
// ("make the hero darker"), and the kind it is to them whatever its tag ("the hero section", a header), and what's
// in it the hero as what it's in ("the hero heading"): its name doesn't say so (it's known by its heading's
// words, "section(Roasted slow.Poured with care.)", or an id like header#top).
func vmcCmpCallHero(names []vmcCmpNameWords, byName map[string]VMCPart, order []string) {
	heroes := vmcCmpHeroes(byName, order)
	if len(heroes) == 0 {
		return
	}
	for i := range names {
		n := &names[i]
		switch {
		case heroes[n.part]:
			if !vmcCmpHasWord(n.mods, "hero") && !vmcCmpHasWord(n.mains, "hero") {
				n.mods = append(slices.Clip(n.mods), "hero")
			}
			if !vmcCmpHasWord(n.ids, "hero") {
				n.ids = append(slices.Clip(n.ids), "hero")
			}
			if !vmcCmpHasWord(n.mains, "section") {
				n.mains = append(slices.Clip(n.mains), "section")
			}
		case vmcCmpInHero(byName, n.part, heroes) && !vmcCmpHasWord(n.context, "hero") && !vmcCmpHasWord(n.mods, "hero"):
			n.context = append(slices.Clip(n.context), "hero")
		}
	}
}

// vmcCmpHeroes are the names of a page's hero, the first thing on it a visitor sees: the innermost header or
// section round the page's h1 that's as wide as the page, starts in its first screen and is taller than a bar
// (a quarter of the screen). Renamed between the two rounds, both its names. None on a page whose landmarks
// have no boxes, or whose h1 isn't in such a block.
func vmcCmpHeroes(byName map[string]VMCPart, order []string) map[string]bool {
	width := 0.0
	for _, n := range order {
		if p := byName[n]; vmcCmpIsLandmark(p) && vmcCmpHasBox(p) {
			width = max(width, p.Box[1][0]-p.Box[0][0])
		}
	}
	if width <= 0 {
		return nil
	}
	heroes := map[string]bool{}
	for _, n := range order {
		if h := byName[n]; strings.ToLower(h.Type) != "h1" || !vmcCmpIsLandmark(h) {
			continue
		}
		seen := map[string]bool{n: true}
		for a := vmcCmpLandmarkParent(byName, n); a != "" && !seen[a]; a = vmcCmpLandmarkParent(byName, a) {
			seen[a] = true
			p := byName[a]
			if t := strings.ToLower(p.Type); (t == "header" || t == "section") && vmcCmpHasBox(p) &&
				p.Box[1][0]-p.Box[0][0] >= vmcCmpHeroWide*width && p.Box[0][1] < vmcPageDesktopH &&
				p.Box[1][1]-p.Box[0][1] >= vmcPageDesktopH/4 {
				heroes[a] = true
				break
			}
		}
	}
	return heroes
}

// vmcCmpInHero says whether a landmark is inside one of the heroes.
func vmcCmpInHero(byName map[string]VMCPart, name string, heroes map[string]bool) bool {
	seen := map[string]bool{name: true}
	for a := vmcCmpLandmarkParent(byName, name); a != "" && !seen[a]; a = vmcCmpLandmarkParent(byName, a) {
		if heroes[a] {
			return true
		}
		seen[a] = true
	}
	return false
}

// vmcCmpLandmarkParent is the landmark a page's landmark is in: as measured, else from its selector path.
func vmcCmpLandmarkParent(byName map[string]VMCPart, name string) string {
	if p := byName[name].Parent; p != "" {
		return p
	}
	return vmcCmpPageParent(name, byName)
}

// vmcCmpSelectorSegments splits a selector path into its steps ("main > section:nth-of-type(2) > h2"), at its
// combinators outside brackets and quotes.
func vmcCmpSelectorSegments(sel string) []string {
	var out []string
	var b strings.Builder
	depth := 0
	quote := rune(0)
	for _, r := range sel {
		switch {
		case quote != 0:
			if r == quote {
				quote = 0
			}
		case r == '"' || r == '\'':
			quote = r
		case r == '(' || r == '[':
			depth++
		case r == ')' || r == ']':
			depth--
		case depth == 0 && (r == '>' || r == ' ' || r == '+' || r == '~'):
			if s := strings.TrimSpace(b.String()); s != "" {
				out = append(out, s)
			}
			b.Reset()
			continue
		}
		b.WriteRune(r)
	}
	if s := strings.TrimSpace(b.String()); s != "" {
		out = append(out, s)
	}
	return out
}

// vmcCmpSegmentWords is a selector step's tag and the words of its id and classes ("section#pricing-plans" is
// section, and pricing and plan).
func vmcCmpSegmentWords(seg string) (string, []string) {
	i := 0
	for i < len(seg) && (seg[i] >= 'a' && seg[i] <= 'z' || seg[i] >= 'A' && seg[i] <= 'Z' || seg[i] >= '0' && seg[i] <= '9' || seg[i] == '-') {
		i++
	}
	tag := strings.ToLower(seg[:i])
	var words []string
	for i < len(seg) {
		switch c := seg[i]; {
		case c == '#' || c == '.':
			j := i + 1
			for j < len(seg) && seg[j] != '#' && seg[j] != '.' && seg[j] != ':' && seg[j] != '[' {
				j++
			}
			for _, raw := range vmcCmpSplitName(seg[i+1 : j]) {
				if w, _ := vmcCmpSingular(raw); !vmcCmpHasWord(words, w) {
					words = append(words, w)
				}
			}
			i = j
		case c == '(' || c == '[':
			// :nth-of-type(2), [data-x]: no words of its own
			depth := 0
			for ; i < len(seg); i++ {
				if seg[i] == '(' || seg[i] == '[' {
					depth++
				} else if seg[i] == ')' || seg[i] == ']' {
					if depth--; depth == 0 {
						break
					}
				}
			}
			i++
		default:
			i++
		}
	}
	return tag, words
}

// ---------- markup to parts ----------

// vmcMarkupParts are the parts under the person's markup, most first. markupPNG is drawn over a view of the
// round they saw: red on the model means wrong here (strongly red strokes: red over 170, green and blue under
// 90; other colours, such as green for a true outline, name nothing). idsPNG is that view's ids pass and ids
// each part's colour in it ("#rrggbb"). The markup is scaled to the ids pass's size when it isn't, the strokes
// are grown 3 pixels, and what a closed loop holds counts as marked. A part needs 20 pixels marked, and a third
// as many as the part the mark is mostly on (a circle round the bucket doesn't name the end of the arm in front
// of it), unless the mark covers two thirds of what shows of it (the teeth inside the circle are named). It
// leans to naming fewer: a part named by mistake counts as asked about, and isn't guarded that round.
func vmcMarkupParts(markupPNG, idsPNG string, ids map[string]string) []string {
	return vmcMarkupPartsOver(markupPNG, "", idsPNG, ids)
}

// vmcMarkupPartsOver is vmcMarkupParts for a markup that may have been drawn over under, a picture Chimera made
// of the view (brief-2.png: the view laid on a canvas of whole 32 px tiles, boxed and named in red). When the
// markup is that picture's size, what's still as that picture has it isn't the person's (Chimera's boxes,
// plates and traces), and the view's own part of the canvas is cut out of it before it's laid over the view.
func vmcMarkupPartsOver(markupPNG, under, idsPNG string, ids map[string]string) []string {
	if len(ids) == 0 {
		return nil
	}
	mk, err := vmcDecodeAny(markupPNG)
	if err != nil {
		return nil
	}
	idImg, err := vmcReadPNG(idsPNG)
	if err != nil {
		return nil
	}
	w, h := idImg.Rect.Dx(), idImg.Rect.Dy()
	if under != "" {
		if u, err := vmcReadPNG(under); err == nil && u.Rect.Size() == mk.Rect.Size() {
			mk = vmcCmpMarkupOver(mk, u, w, h)
		}
	}
	strokes := vmcCmpGrow(vmcCmpRedStrokes(mk, w, h), w, h, vmcCmpMarkupGrow)
	marked := vmcCmpFillLoops(strokes, w, h)

	parts := vmcCmpDecodeIDs(idImg, ids)
	shown := make([]int, len(parts.names)+1)
	for _, k := range parts.at {
		shown[k]++
	}
	// Each mark (a stroke, or a loop with what it holds) on its own: what each part has of it.
	total := map[string]int{}
	taken := make([]bool, len(marked))
	count := make([]int, len(parts.names)+1)
	var seen []uint16
	var stack []int32
	for start := range marked {
		if !marked[start] || taken[start] {
			continue
		}
		taken[start] = true
		stack = append(stack[:0], int32(start))
		seen = seen[:0]
		loop := false // the mark holds pixels no stroke covers: a loop, and what it holds
		for len(stack) > 0 {
			i := int(stack[len(stack)-1])
			stack = stack[:len(stack)-1]
			if !strokes[i] {
				loop = true
			}
			if k := parts.at[i]; k != 0 {
				if count[k] == 0 {
					seen = append(seen, k)
				}
				count[k]++
			}
			x := i % w
			for _, j := range [4]int{i - 1, i + 1, i - w, i + w} {
				if j < 0 || j >= len(marked) || (j == i-1 && x == 0) || (j == i+1 && x == w-1) {
					continue
				}
				if marked[j] && !taken[j] {
					taken[j] = true
					stack = append(stack, int32(j))
				}
			}
		}
		most := 0
		for _, k := range seen {
			most = max(most, count[k])
		}
		for _, k := range seen {
			n := count[k]
			beside := float64(n) >= vmcCmpMarkupShare*float64(most) &&
				(!loop || n == most || float64(n) >= vmcCmpMarkupLoopSelf*float64(shown[k]))
			if n >= vmcCmpMarkupMin && (beside || 3*n >= 2*shown[k]) {
				total[parts.names[k-1]] += n
			}
			count[k] = 0
		}
	}
	out := make([]string, 0, len(total))
	for p := range total {
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool {
		if total[out[i]] != total[out[j]] {
			return total[out[i]] > total[out[j]]
		}
		return out[i] < out[j]
	})
	return out
}

// vmcCmpMarkupOver is a markup drawn over under (the same size): the person's strokes alone, cut to the view's
// part of under's canvas when under is a view laid on a canvas of whole tiles (vmcShotArea).
func vmcCmpMarkupOver(mk, under *image.NRGBA, w, h int) *image.NRGBA {
	out := image.NewNRGBA(mk.Rect)
	copy(out.Pix, mk.Pix)
	for i := 0; i+3 < len(out.Pix); i += 4 {
		same := true
		for c := 0; c < 3; c++ {
			if vmcCmpAbsInt(int(out.Pix[i+c])-int(under.Pix[i+c])) > vmcCmpPixLevels {
				same = false
			}
		}
		if same {
			out.Pix[i+3] = 0 // as Chimera drew it: not a stroke
		}
	}
	if area, ok := vmcShotArea(mk.Rect.Dx(), mk.Rect.Dy(), w, h); ok && area != out.Rect {
		cut := image.NewNRGBA(image.Rect(0, 0, area.Dx(), area.Dy()))
		for y := 0; y < area.Dy(); y++ {
			copy(cut.Pix[y*cut.Stride:(y+1)*cut.Stride], out.Pix[(area.Min.Y+y)*out.Stride+area.Min.X*4:])
		}
		out = cut
	}
	return out
}

// vmcCmpChimeraRed says whether a colour is one Chimera draws in red (a changes picture's outline, a brief's
// boxes and plates, a filmstrip's undone mark, and the boxes' red of briefs drawn before they were one red),
// within what saving a picture again can shift it.
func vmcCmpChimeraRed(r, g, b uint8) bool {
	for _, c := range [][3]uint8{{vmcCmpChangeRed.R, vmcCmpChangeRed.G, vmcCmpChangeRed.B}, {vmcBoxRed.R, vmcBoxRed.G, vmcBoxRed.B},
		{vmcUndone.R, vmcUndone.G, vmcUndone.B}, {255, 24, 24}} {
		if vmcCmpAbsInt(int(r)-int(c[0])) <= 6 && vmcCmpAbsInt(int(g)-int(c[1])) <= 6 && vmcCmpAbsInt(int(b)-int(c[2])) <= 6 {
			return true
		}
	}
	return false
}

// vmcCmpRedStrokes is where a markup is strongly red, at w × h. Scaled down, a pixel is red when any markup pixel
// it covers is, so a thin stroke isn't lost. Chimera's own reds (vmcCmpChimeraRed) aren't strokes.
func vmcCmpRedStrokes(mk *image.NRGBA, w, h int) []bool {
	mw, mh := mk.Rect.Dx(), mk.Rect.Dy()
	isRed := func(x, y int) bool {
		p := mk.Pix[(y*mw+x)*4:]
		if p[3] <= 127 || vmcCmpChimeraRed(p[0], p[1], p[2]) {
			return false
		}
		return p[0] > 170 && p[1] < 90 && p[2] < 90
	}
	out := make([]bool, w*h)
	if mw >= w && mh >= h {
		for my := 0; my < mh; my++ {
			y := min(h-1, my*h/mh)
			for mx := 0; mx < mw; mx++ {
				if isRed(mx, my) {
					out[y*w+min(w-1, mx*w/mw)] = true
				}
			}
		}
		return out
	}
	// A markup smaller than the view: each of the view's pixels from the markup pixel it falls in.
	for y := 0; y < h; y++ {
		my := min(mh-1, y*mh/h)
		for x := 0; x < w; x++ {
			out[y*w+x] = isRed(min(mw-1, x*mw/w), my)
		}
	}
	return out
}

// vmcCmpFillLoops is the strokes and what their closed loops hold: everything the picture's edges can't reach
// without crossing a stroke.
func vmcCmpFillLoops(strokes []bool, w, h int) []bool {
	outside := make([]bool, len(strokes))
	var stack []int32
	push := func(i int) {
		if !strokes[i] && !outside[i] {
			outside[i] = true
			stack = append(stack, int32(i))
		}
	}
	for x := 0; x < w; x++ {
		push(x)
		push((h-1)*w + x)
	}
	for y := 0; y < h; y++ {
		push(y * w)
		push(y*w + w - 1)
	}
	for len(stack) > 0 {
		i := int(stack[len(stack)-1])
		stack = stack[:len(stack)-1]
		x := i % w
		if x > 0 {
			push(i - 1)
		}
		if x < w-1 {
			push(i + 1)
		}
		if i >= w {
			push(i - w)
		}
		if i+w < len(strokes) {
			push(i + w)
		}
	}
	out := make([]bool, len(strokes))
	for i := range out {
		out[i] = !outside[i]
	}
	return out
}

// ---------- said against done ----------

// vmcClaims are the claims in the model's note (its ```vmc block: what it changed and why, a line each), each
// checked against what was measured. A line that says it changed something gives a claim for each part its
// "what" names (vmcAskedParts on the line before its "because"), Done when that part has a change of its own
// this round (not one it only went along with). A line that names no part is checked against the round as a
// whole. Lines that say what wasn't changed aren't claims.
func vmcClaims(note string, parts []VMCPart, changes []VMCChange) []VMCClaim {
	// Parts removed or renamed are in the changes, not among this round's parts: a claim can name them too.
	all := append([]VMCPart(nil), parts...)
	have := map[string]bool{}
	for _, p := range parts {
		have[p.Name] = true
	}
	done := map[string]bool{}
	kinds := map[string]bool{}
	renamedTo := map[string]string{}
	for _, c := range changes {
		if c.Kind == "renamed" {
			renamedTo[strings.TrimPrefix(c.Words, "renamed from ")] = c.Part
		}
		if c.Followed != "" || c.Kind == "out" {
			continue
		}
		done[c.Part] = true
		kinds[c.Kind] = true
		names := []string{c.Part}
		if c.Kind == "renamed" {
			old := strings.TrimPrefix(c.Words, "renamed from ")
			done[old] = true
			names = append(names, old)
		}
		for _, n := range names {
			if !have[n] {
				all = append(all, VMCPart{Name: n})
				have[n] = true
			}
		}
	}
	var out []VMCClaim
	lines := strings.Split(strings.ReplaceAll(note, "\r\n", "\n"), "\n")
	if len(lines) > vmcCmpNoteLinesRead {
		lines = lines[:vmcCmpNoteLinesRead]
	}
	for _, line := range lines {
		said, what, ok := vmcCmpClaimLine(line)
		if !ok {
			continue
		}
		// What changed is named before where it went ("added a beacon on the cab roof": the beacon), and before
		// why ("made it longer so it reaches the bucket": not the bucket). A claim that names no part there is
		// checked by its kind of change: the cab and the bucket are where and why, never what was done.
		what = strings.TrimSpace(what)
		if loc := vmcCmpClaimWhereRe.FindStringIndex(what); loc != nil && loc[0] > 0 {
			what = what[:loc[0]]
		}
		named := vmcAskedParts(what, all)
		// A part named by its old name and its new one is one part: its new name.
		var once []string
		for _, n := range named {
			if r, ok := renamedTo[n]; ok {
				n = r
			}
			once = vmcAddName(once, n)
		}
		named = once
		if len(named) > 3 {
			named = named[:3]
		}
		if len(named) == 0 {
			out = append(out, VMCClaim{Said: said, Done: vmcCmpClaimKindDone(said, kinds)})
		}
		for _, p := range named {
			out = append(out, VMCClaim{Said: said, Part: p, Done: done[p]})
		}
		if len(out) >= vmcCmpClaimsMax {
			return out[:vmcCmpClaimsMax]
		}
	}
	return out
}

var (
	vmcCmpClaimBulletRe = regexp.MustCompile(`^\s*(?:[-*•+]|\d{1,3}[.)])\s+`)
	vmcCmpClaimLeadRe   = regexp.MustCompile(`(?i)^(?:what i changed|what changed|changed|changes|change|done|fixed|edits?|did)\s*[:\-–—]\s*`)
	vmcCmpClaimWhyRe    = regexp.MustCompile(`(?i)(?:\s+(?:because|since|so that|so|as asked|as you asked|as requested|which|to fix|to match|to avoid|to stop|to keep|to make|to give|in order to)\b|\s*[:;]\s|\s+[-–—]\s+|\s+\()`)
	vmcCmpClaimNotRe    = regexp.MustCompile(`(?i)^(?:no|not|nothing|none|didn't|did not|don't|do not|kept|keep|unchanged|still|todo|to do|next|should|could|would|will|i'll|i will|need|needs|maybe|perhaps|if|note|question|why)\b`)
	vmcCmpClaimNotInRe  = regexp.MustCompile(`(?i)\b(?:unchanged|untouched|as before|didn't touch|did not touch|not changed|no change|didn't change|did not change)\b|\bleft\b[^.;]*\b(?:alone|as (?:it|they) (?:was|were|is|are))\b`)
	vmcCmpClaimWhereRe  = regexp.MustCompile(`(?i)\s(?:on|onto|to|at|in|into|beside|next to|behind|above|below|under|over|from|against|near|along|towards?|by|with)\s`)
	// A line that says how a part is now ("Counterweight: bigger, as asked") claims a change too, unless it
	// only says how it could be ("Tracks: could be wider").
	vmcCmpClaimMoreRe  = regexp.MustCompile(`(?i)\b(?:bigger|smaller|larger|longer|shorter|wider|narrower|taller|higher|thicker|thinner|deeper|shallower|darker|lighter|brighter|bolder|heavier|slimmer|flatter|rounder|sharper|steeper|closer|further|farther)\b`)
	vmcCmpClaimModalRe = regexp.MustCompile(`(?i)\b(?:could|should|would|might|may|must|need|needs|want|wants|ought|maybe|perhaps|too)\b`)
	vmcCmpClaimVerbRe  = regexp.MustCompile(`(?i)\b(?:mov|rotat|turn|flip|mirror|resiz|scal|shorten|lengthen|extend|widen|narrow|thicken|thinn|rais|lower|lift|drop|shift|nudg|offset|align|cent(?:er|re)|fix|chang|adjust|tweak|set|made|make|increas|decreas|reduc|enlarg|shrank|shrunk|shrink|grew|grow|add|remov|delet|renam|recolo|repaint|paint|colou?r|retextur|reshap|rebuil|replac|swap|bevel|smooth|subdivid|extrud|cut|trim|split|join|merg|put|plac|position|angl|tilt|spun|spin|flatten|round|sharpen|straighten|bent|bend|open|clos|hid|show|unhid|built|correct|redid|redo|rework|updat)\w*`)
)

// vmcCmpClaimLine reads one line of a note: the claim as said, the part of it that says what was changed (before
// the why), and whether it's a claim at all.
func vmcCmpClaimLine(line string) (said, what string, ok bool) {
	s := strings.TrimSpace(line)
	if s == "" || strings.HasPrefix(s, "```") || strings.HasPrefix(s, "#") {
		return "", "", false
	}
	s = vmcCmpClaimBulletRe.ReplaceAllString(s, "")
	led := vmcCmpClaimLeadRe.MatchString(s) // "Changed: …" says it's a change whatever its verb
	s = strings.TrimSpace(vmcCmpClaimLeadRe.ReplaceAllString(s, ""))
	if s == "" || vmcCmpClaimNotRe.MatchString(s) || vmcCmpClaimNotInRe.MatchString(s) {
		return "", "", false
	}
	says := vmcCmpClaimMoreRe.MatchString(s) && !vmcCmpClaimModalRe.MatchString(s)
	if !led && !says && !vmcCmpClaimVerbRe.MatchString(s) && !strings.Contains(s, "→") && !strings.Contains(s, "->") {
		return "", "", false
	}
	said = s
	if r := []rune(said); len(r) > vmcCmpClaimSaidMax {
		said = string(r[:vmcCmpClaimSaidMax]) + "…"
	}
	what = s
	if loc := vmcCmpClaimWhyRe.FindStringIndex(s); loc != nil && loc[0] > 0 {
		what = s[:loc[0]]
	}
	return said, what, true
}

// vmcCmpClaimKinds are the kinds of change a claim's words say, by the start of a word.
var vmcCmpClaimKinds = func() []struct {
	re   *regexp.Regexp
	kind string
} {
	var out []struct {
		re   *regexp.Regexp
		kind string
	}
	for _, k := range [][2]string{
		{"remov", "removed"}, {"delet", "removed"}, {"add", "added"}, {"renam", "renamed"},
		{"rotat", "turned"}, {"turn", "turned"}, {"spun", "turned"}, {"flip", "mirrored"}, {"mirror", "mirrored"},
		{"mov", "moved"}, {"shift", "moved"}, {"rais", "moved"}, {"lower", "moved"}, {"scal", "resized"},
		{"resiz", "resized"}, {"shorten", "resized"}, {"lengthen", "resized"}, {"widen", "resized"},
		{"narrow", "resized"}, {"repaint", "repainted"}, {"paint", "repainted"}, {"colo", "repainted"},
		{"hid", "hidden"}, {"text", "retexted"}, {"styl", "restyled"}, {"font", "restyled"},
	} {
		out = append(out, struct {
			re   *regexp.Regexp
			kind string
		}{regexp.MustCompile(`(?i)\b` + k[0]), k[1]})
	}
	return out
}()

// vmcCmpClaimKindDone checks a claim that names no part against the round as a whole: done when the round has a
// change of the kind it says ("removed the exhaust" and a part was removed), or, when it says no kind, any
// change of a part's own.
func vmcCmpClaimKindDone(said string, kinds map[string]bool) bool {
	for _, k := range vmcCmpClaimKinds {
		if k.re.MatchString(said) {
			return kinds[k.kind]
		}
	}
	return len(kinds) > 0
}
