package main

// A page held against itself, before a change and after it (hydra_tried.go). In the night to Dec 29 2026 two mends out of
// three took something away that nobody had tried: a line was gone that filled the choices of a second city, and a list
// jumped to its end each time it was drawn anew. What had been sent back was mended both times, so looking only at that said
// all was well.
//
// So everything that was done to the page before is done again, step for step, and at each step it's asked what was there
// then and isn't now: a part with a name that's empty, a list with fewer choices, fewer things to use, a drawing with nothing
// on it, hardly any words, a list that has moved by itself, a button that does nothing any more. What a page does differently
// by itself, from one opening to the next, isn't held against the change, and what looks lost is looked at once more on both.

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
)

// triedLoss is something that was there before a change and isn't after it.
type triedLoss struct {
	Kind string // part, list, uses, drawing, words, stands, dead or cant
	At   string // which one
	Name string // what a person would call it
	Said string // in words, for the model
	Walk int    // the walk it was seen on,
	Step int    // and after how many of its steps
	View bool   // it's about what shows and what a press does, not about what there is
}

func (l triedLoss) key() string { return l.Kind + " " + l.At }

// short is a loss as the person is told of it.
func (l triedLoss) short() string {
	name, itself := strings.CutPrefix(firstOf(l.Name, strings.TrimPrefix(l.At, "#")), "=")
	switch l.Kind {
	case "part":
		if itself {
			return "“" + name + "” was gone"
		}
		return "what stands in “" + name + "” was gone"
	case "list":
		return "“" + name + "” had fewer choices"
	case "uses":
		return "there was less to press and fill in"
	case "drawing":
		return "a drawing was empty"
	case "words":
		return "most of its words were gone"
	case "stands":
		return "“" + name + "” had moved by itself"
	}
	return "“" + name + "” did nothing any more"
}

// triedVerdict is what a change did to a page.
type triedVerdict struct {
	Gone  []*triedFault // what was wrong and isn't any more
	Still []*triedFault // what still is
	Came  []*triedFault // what wasn't
	On    []*triedFault // of what came: only what lay behind something that's gone now, at the same place
	Lost  []triedLoss
}

// kept says whether a change is better than what was there: something is mended, and nothing is worse.
func (v triedVerdict) kept() bool { return len(v.Gone) > 0 && len(v.Came) == 0 && len(v.Lost) == 0 }

// further says whether it at least got past something.
func (v triedVerdict) further() bool { return len(v.On) > 0 && len(v.Came) == 0 && len(v.Lost) == 0 }

// compareTried holds a round against the one before the change. again does a walk once more, on the page before (old) and on
// the page after, for what looks lost.
func compareTried(was, is *triedRound, again func(old bool, walk *triedWalk) *triedWalk) (v triedVerdict) {
	pairs := is.pairs(was)
	seen := map[string]bool{}
	for _, w := range is.Walks {
		for _, k := range w.Found {
			seen[k] = true
		}
	}
	had := map[string]bool{}
	for _, w := range was.Walks {
		for _, k := range w.Found {
			had[k] = true
		}
	}
	// What was wrong: gone when it was got to again, and it didn't come.
	for _, f := range was.Faults {
		switch at := reached(f, pairs); {
		case seen[f.Key]:
			v.Still = append(v.Still, f)
		case !at:
			v.Still = append(v.Still, f)
			if n, p := f.pairIn(pairs); p.is != nil && p.is.Cant != "" && !p.was.brokeAtOnce() {
				v.Lost = append(v.Lost, cantLoss(p.is, n))
			}
		default:
			v.Gone = append(v.Gone, f)
		}
	}
	for _, f := range is.Faults {
		if had[f.Key] {
			continue
		}
		if i := slices.IndexFunc(v.Gone, func(g *triedFault) bool { return g.Kind == f.Kind && afterTheSame(g, f) }); i >= 0 {
			v.Still, v.On = append(v.Still, f), append(v.On, f)
			v.Gone = slices.Delete(v.Gone, i, i+1)
			continue
		}
		n := slices.IndexFunc(pairs, func(p triedPair) bool { return slices.Contains(p.is.Found, f.Key) })
		if n < 0 { // on ground nobody had been on before: it may have been so all along
			v.Still = append(v.Still, f)
			continue
		}
		if again != nil { // it may come now and then: then it isn't the change's doing
			if w := again(true, pairs[n].was); w != nil && slices.Contains(w.Found, f.Key) {
				v.Still = append(v.Still, f)
				continue
			}
		}
		v.Came = append(v.Came, f)
	}
	for _, l := range lossesOf(was, is, pairs, again) {
		if !slices.ContainsFunc(v.Lost, func(o triedLoss) bool { return o.key() == l.key() }) {
			v.Lost = append(v.Lost, l)
		}
	}
	return v
}

// triedPair is a walk before a change, and the same after it.
type triedPair struct{ was, is *triedWalk }

// pairs are the walks of a round that were done again in this one.
func (is *triedRound) pairs(was *triedRound) (out []triedPair) {
	for _, w := range was.Walks {
		if i := slices.IndexFunc(is.Walks, func(n *triedWalk) bool { return n.of == w }); i >= 0 {
			out = append(out, triedPair{w, is.Walks[i]})
		}
	}
	return out
}

// pairIn is the walk that found a fault, and the same done again.
func (f *triedFault) pairIn(pairs []triedPair) (int, triedPair) {
	for n, p := range pairs {
		if slices.Contains(p.was.Found, f.Key) {
			return n, p
		}
	}
	return 0, triedPair{}
}

// brokeAtOnce says whether the page threw an error as it opened.
func (w *triedWalk) brokeAtOnce() bool {
	for i, k := range w.Found {
		if w.FoundAt[i] == 0 && strings.HasPrefix(k, "broke ") {
			return true
		}
	}
	return false
}

// reached says whether the place where a fault was met was got to again.
func reached(f *triedFault, pairs []triedPair) bool {
	for _, p := range pairs {
		if at := slices.Index(p.was.Found, f.Key); at >= 0 && len(p.is.Steps) >= p.was.FoundAt[at] {
			return true
		}
	}
	return false
}

// afterTheSame says whether two faults were met after the same thing was done.
func afterTheSame(a, b *triedFault) bool {
	last := func(f *triedFault) (s triedStep) {
		if n := len(f.Steps); n > 0 {
			s = f.Steps[n-1]
		}
		return s
	}
	x, y := last(a), last(b)
	return x.Do == y.Do && (x.Css == y.Css || x.Words == y.Words && x.Sort == y.Sort)
}

func cantLoss(w *triedWalk, n int) triedLoss {
	s := w.next
	return triedLoss{Kind: "cant", View: true, At: s.Css, Name: s.Words, Walk: n, Step: len(w.Steps), Said: "“" + firstOf(s.Words, s.Css) + "” can't be used any more: " + w.Cant}
}

// lossesOf are what's gone, each once, and only what's gone again when both are looked at once more.
func lossesOf(was, is *triedRound, pairs []triedPair, again func(bool, *triedWalk) *triedWalk) (out []triedLoss) {
	// A page that changes by itself: what the openings before the change don't agree on says nothing.
	loads := map[bool][]triedMarks{}
	for _, w := range was.Walks {
		loads[w.Narrow] = append(loads[w.Narrow], w.Load)
	}
	unsteady := map[string]bool{}
	for _, all := range loads {
		for _, a := range all[1:] {
			for _, l := range slices.Concat(lossesAt(all[0], a, true), lossesAt(a, all[0], true)) {
				unsteady[l.key()] = true
			}
		}
	}
	names := map[string]string{}
	for _, w := range was.Walks {
		for k, n := range w.Load.Names {
			names[k] = firstOf(names[k], n)
		}
	}
	had := map[string]bool{}
	restless := was.Restless || is.Restless
	note := func(l triedLoss, n, step int) {
		if had[l.key()] || unsteady[l.key()] || restless && l.Kind == "dead" {
			return
		}
		had[l.key()] = true
		l.Walk, l.Step, l.Name = n, step, firstOf(l.Name, names[l.At])
		out = append(out, l)
	}
	for n, p := range pairs {
		for _, l := range pairLosses(p) {
			note(l, n, l.Step)
		}
	}
	// A list with nothing in it can't be used either: that's said already.
	out = slices.DeleteFunc(out, func(l triedLoss) bool {
		return (l.Kind == "cant" || l.Kind == "dead") && slices.ContainsFunc(out, func(o triedLoss) bool { return o.Kind != l.Kind && o.At == l.At })
	})
	if len(out) == 0 || again == nil {
		return out
	}
	// Once more on both, those that were seen on one walk together.
	byWalk := map[int][]triedLoss{}
	for _, l := range out {
		byWalk[l.Walk] = append(byWalk[l.Walk], l)
	}
	sure := map[string]bool{}
	for i, n := range slices.Sorted(maps.Keys(byWalk)) {
		if i >= 4 { // so many at once: it's the change's doing
			for _, l := range byWalk[n] {
				sure[l.key()] = true
			}
			continue
		}
		p := pairs[n]
		var p2 triedPair
		sideBySide(2, func(i int) {
			if i == 0 {
				p2.was = again(true, p.was)
			} else {
				p2.is = again(false, p.was)
			}
		})
		losses := byWalk[n] // when they can't be looked at, it's taken for gone: the page goes back to how it was
		if p2.was != nil && p2.is != nil {
			losses = pairLosses(p2)
		}
		for _, l := range losses {
			sure[l.key()] = true
		}
	}
	return slices.DeleteFunc(out, func(l triedLoss) bool { return !sure[l.key()] })
}

// pairLosses are what's gone on one walk. From the step on that had broken the page nothing is alike any more: what a
// mended button does is news. And a page that broke as it opened never got to its first view. What it holds may be missed
// then, but not that a part doesn't show now, or that the tab it opens with has nothing left to do: a mend that was right was
// taken back for that (Dec 29 2026).
func pairLosses(p triedPair) (out []triedLoss) {
	half := p.was.brokeAtOnce()
	add := func(ls []triedLoss, step int) {
		for _, l := range ls {
			if !(half && l.View) && !slices.ContainsFunc(out, func(o triedLoss) bool { return o.key() == l.key() }) {
				l.Step = step
				out = append(out, l)
			}
		}
	}
	add(lossesAt(p.was.Load, p.is.Load, true), 0)
	alike := len(p.was.Marks)
	if p.was.Broke {
		alike--
	}
	for i := range alike {
		if i >= len(p.is.Marks) {
			if p.is.Cant != "" {
				add([]triedLoss{cantLoss(p.is, 0)}, i)
			}
			break
		}
		if p.is.Broke && i == len(p.is.Marks)-1 {
			break // it broke there: that's told of as a fault
		}
		add(lossesAt(p.was.Marks[i], p.is.Marks[i], false), i+1)
		if s := p.was.Steps[i]; p.was.Marks[i].Did && !p.is.Marks[i].Did && !strings.HasPrefix(s.Sort, triedDrawing) {
			add([]triedLoss{{Kind: "dead", View: true, At: s.Css, Name: s.Words, Said: "nothing happens any more when " + strings.TrimSuffix(s.said(), ".")}}, i+1)
		}
	}
	return out
}

// lossesAt are what a page held at one moment and doesn't at the same moment after its change. load: it has just opened.
func lossesAt(a, b triedMarks, load bool) (out []triedLoss) {
	add := func(kind, at, format string, args ...any) {
		out = append(out, triedLoss{Kind: kind, At: at, Said: fmt.Sprintf(format, args...), View: kind == "uses" || kind == "words" || kind == "stands"})
	}
	for _, k := range slices.Sorted(maps.Keys(a.Parts)) {
		x, y := a.Parts[k], b.Parts[k]
		full := func(p [4]int) bool { return p[2]+p[3] > 0 }
		holds := func(p [4]int) string {
			if p[2] > 0 {
				return countOf(p[2], "element", "elements") + " and " + countOf(p[3], "character", "characters")
			}
			return countOf(p[3], "character", "characters")
		}
		switch {
		case !full(x):
		case y[0] == 0:
			add("part", k, "`%s` isn't there any more: it held %s", k, holds(x))
		case !full(y):
			add("part", k, "`%s` is empty: it held %s", k, holds(x))
		case x[1] > 0 && y[1] == 0:
			add("part", k, "`%s` doesn't show any more: it held %s", k, holds(x))
			out[len(out)-1].View = true
		case (x[2] >= 6 || x[3] >= 60) && y[2]*2 < x[2]+1 && y[3]*2 < x[3]+1:
			add("part", k, "`%s` holds %s, where it held %s", k, holds(y), holds(x))
		}
	}
	for _, k := range slices.Sorted(maps.Keys(a.Lists)) {
		if n, m := a.Lists[k], b.Lists[k]; m < n {
			add("list", k, "the list `%s` has %s, where it had %d", k, countOf(m, "choice", "choices"), n)
		}
	}
	total := func(m triedMarks) (n int) {
		for k, c := range m.Uses {
			if !strings.HasSuffix(k, " off") {
				n += c
			}
		}
		return n
	}
	if n, m := total(a), total(b); m < n {
		var which []string
		for _, k := range slices.Sorted(maps.Keys(a.Uses)) {
			if a.Uses[k] > b.Uses[k] && !strings.HasSuffix(k, " off") {
				which = append(which, fmt.Sprintf("%s (%d before, %d now)", sortSaid(k), a.Uses[k], b.Uses[k]))
			}
		}
		add("uses", "uses", "there are %d things to use, where there were %d: fewer of %s", m, n, andList(which[:min(len(which), 4)]))
	}
	for _, k := range slices.Sorted(maps.Keys(a.Drawn)) {
		if y, there := b.Drawn[k]; a.Drawn[k] == 1 && there && y == 0 {
			add("drawing", k, "nothing is drawn on `%s` any more", k)
		} else if a.Drawn[k] == 1 && !there && len(b.Drawn) < len(a.Drawn) {
			add("drawing", k, "the drawing `%s` isn't there any more", k)
		}
	}
	if a.Words >= 160 && b.Words*2 < a.Words {
		add("words", "words", "the page shows %d characters, where it showed %d", b.Words, a.Words)
	}
	for _, k := range slices.Sorted(maps.Keys(a.Stands)) {
		x, y := a.Stands[k], b.Stands[k]
		if _, there := b.Stands[k]; !there {
			continue
		}
		from, to, far := x[0], y[0], max(40, min(x[1], y[1])/5)
		if !load { // what it did by itself since something was done: how far a click had to scroll says nothing
			_, moved := a.Moved[k]
			_, moves := b.Moved[k]
			if !moved || !moves {
				continue
			}
			from, to = a.Moved[k], b.Moved[k]
		}
		if d := to - from; (d > far || -d > far) && (from > -8 && from < 8 || load) {
			switch {
			case load && to >= y[1]-8:
				add("stands", k, "`%s` stands at its end as the page opens, where it stood %s", k, map[bool]string{true: "at its beginning", false: "further up"}[from < 8])
			case load:
				add("stands", k, "`%s` stands %d pixels down as the page opens, where it stood at %d", k, to, from)
			default:
				add("stands", k, "`%s` jumps by %d pixels by itself, where it stayed where it was", k, d)
			}
		}
	}
	return out
}

// sortSaid is a sort of control in words that name it: "button.chip in div.chips".
func sortSaid(sort string) string {
	_, is, _ := strings.Cut(strings.TrimSuffix(sort, " off"), " ")
	is, in, _ := strings.Cut(is, " in ")
	return "`" + strings.TrimSuffix(is, ".") + "`" + map[bool]string{true: " in `" + strings.TrimSuffix(in, ".") + "`"}[strings.Trim(in, ".") != ""]
}

// lookAgain gives compareTried its second look, with a browser for each of the two, and more time after each step: a clock
// that ticks for the first time a moment later isn't gone. before is the page as it was before the change: a file has been
// written over by now (nil: it's in the reply, and there still).
func lookAgain(ctx context.Context, was, is *triedRound, before func() triedPage) func(bool, *triedWalk) *triedWalk {
	return func(old bool, w *triedWalk) *triedWalk {
		r := map[bool]*triedRound{true: was, false: is}[old]
		p := r.page
		if old && before != nil {
			p = before()
		}
		x, _ := startTried(ctx, p, map[bool]int{true: triedNarrow, false: triedWide}[w.Narrow])
		if x == nil {
			return nil
		}
		defer x.stop()
		x.slow = true
		look := &triedRound{page: r.page, Used: map[string]bool{}, src: maps.Clone(r.src), odd: r.odd}
		out := look.again(ctx, x, w)
		if look.Why != "" || ctx.Err() != nil {
			return nil
		}
		return out
	}
}
