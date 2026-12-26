package main

// Numbers that Romulus changes along with what was wrong (twins.go). He had found why nobody could win by walking through
// a crypt's open door, took out the word that did it, and "loosened the threshold slightly": from 0.6 to 0.3, which put it
// into the wall. All of Remus's checks came out right, since they set the hero down behind it, and still nobody could win
// (Dec 26 2026). A balloon had become three times as heavy that way, and its lanterns could be caught from thirty times as
// far.
//
// So once everything has come out right, the numbers he changed go back, all of them or one after the other, and what the
// checks come out right without stays as it was. No model is asked for that.

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// numberMost is how many changed numbers are looked at: whoever changed more has written the page anew.
const numberMost = 6

// newNumber is a number that stands in a page where another stood before: where, what it is, and what it was.
type newNumber struct {
	at      int
	is, was string
}

var anyNumberRe = regexp.MustCompile(`\d+(?:\.\d*)?(?:e-?\d+)?|\.\d+`)

// newNumbers are the numbers in after that took the place of others in before: each stands between the same words there.
func newNumbers(before, after string) (all []newNumber) {
	lines := func(s string) map[string]bool {
		m := map[string]bool{}
		for _, l := range strings.Split(s, "\n") {
			m[strings.TrimSpace(l)] = true
		}
		return m
	}
	had, has := lines(before), lines(after)
	var gone []string
	for _, l := range strings.Split(before, "\n") {
		if !has[strings.TrimSpace(l)] {
			gone = append(gone, l)
		}
	}
	at := 0
	for _, l := range strings.SplitAfter(after, "\n") {
		if len(gone) > 0 && !had[strings.TrimSpace(l)] {
			for _, m := range anyNumberRe.FindAllStringIndex(l, -1) {
				if m[0] > 0 && inWord(l[m[0]-1]) || m[1] < len(l) && inWord(l[m[1]]) {
					continue // a name's, or a colour's
				}
				is, right := l[m[0]:m[1]], strings.TrimRight(l[m[1]:min(len(l), m[1]+8)], "\r\n")
				for _, most := range []int{16, 10, 6} { // (what stands before it may have changed as well)
					left := strings.TrimLeft(l[max(0, m[0]-most):m[0]], " \t")
					re, err := regexp.Compile(regexp.QuoteMeta(left) + `(` + anyNumberRe.String() + `)` + regexp.QuoteMeta(right))
					if err != nil || len(strings.TrimSpace(left)) < 3 {
						break
					}
					was := map[string]bool{}
					for _, g := range gone {
						for _, x := range re.FindAllStringSubmatch(g, -1) {
							was[x[1]] = true
						}
					}
					if len(was) == 0 {
						continue
					}
					for w := range was {
						if len(was) == 1 && w != is {
							all = append(all, newNumber{at + m[0], is, w})
						}
					}
					break
				}
			}
		}
		at += len(l)
	}
	return all
}

// withOld is a page with some of those as they were.
func withOld(page string, some []newNumber) string {
	some = slices.Clone(some)
	slices.SortFunc(some, func(a, b newNumber) int { return b.at - a.at })
	for _, n := range some {
		page = page[:n.at] + n.was + page[n.at+len(n.is):]
	}
	return page
}

// unneeded puts back the numbers that content doesn't need changed: right says whether a version does as well. said is
// what that comes to, for the panel ("": nothing went back).
func unneeded(ctx context.Context, first, content string, right func(string) bool) (next, said string) {
	all := newNumbers(first, content)
	if len(all) == 0 || len(all) > numberMost {
		return content, ""
	}
	back := all
	if !right(withOld(content, all)) {
		if back = nil; len(all) > 1 {
			for _, n := range all {
				if some := append(slices.Clone(back), n); ctx.Err() == nil && right(withOld(content, some)) {
					back = some
				}
			}
		}
	}
	if len(back) == 0 || ctx.Err() != nil {
		return content, ""
	}
	var were []string
	for _, n := range back {
		were = append(were, fmt.Sprintf("%s is %s again", n.is, n.was))
	}
	return withOld(content, back), "What he changed along with it and nothing needed, Chimera took back: " + strings.Join(were, ", ") + "."
}
