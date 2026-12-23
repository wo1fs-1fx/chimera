package main

// What changed in a file a model wrote over, line by line (tool set 13): asked to tick one thing on a list, a small
// model ticked another as well and said all was well, three times of three. Shown what it changed, it sees it.

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

const (
	changesMax    = 30        // changed lines shown, at most
	changeWide    = 160       // letters of one
	changesReckon = 4_000_000 // pairs of lines compared to find them
)

// changedLines says what changed between a file's two versions.
func changedLines(old, now []byte) string {
	split := func(b []byte) []string { return strings.Split(strings.TrimSuffix(string(b), "\n"), "\n") }
	a, b := split(old), split(now)
	from := 0
	for from < len(a) && from < len(b) && a[from] == b[from] {
		from++
	}
	enda, endb := len(a), len(b)
	for enda > from && endb > from && a[enda-1] == b[endb-1] {
		enda, endb = enda-1, endb-1
	}
	was, is := a[from:enda], b[from:endb]
	if len(was) == 0 && len(is) == 0 {
		return " Only the blank line at its end changed."
	}
	if len(was)*len(is) > changesReckon {
		return fmt.Sprintf(" Much of it changed, between lines %s and %s.", fmtNum(from+1), fmtNum(max(endb, from+1)))
	}
	steps := lineSteps(was, is)
	out, in := 0, 0
	for _, s := range steps {
		out, in = out+len(s.out), in+len(s.in)
	}
	if n := max(len(a), len(b)); n > 1 && out >= len(a) && in >= len(b) || out+in > changesMax && out+in > n {
		if out >= len(a) && in >= len(b) {
			return " All of it changed."
		}
		return fmt.Sprintf(" Most of it changed: %s taken out, %d put in.", countOf(out, "line", "lines"), in)
	}
	var t strings.Builder
	t.WriteString(" What changed (- was, + is now):\n```\n")
	left, told := changesMax, 0
	for _, s := range steps {
		if left <= 0 {
			break
		}
		fmt.Fprintf(&t, "@@ line %d @@\n", from+s.at+1)
		for i := range s.out {
			if left--; left < 0 {
				break
			}
			told++
			other := ""
			if i < len(s.in) {
				other = s.in[i]
			}
			t.WriteString("- " + cutChange(s.out[i], other) + "\n")
		}
		for i := range s.in {
			if left--; left < 0 {
				break
			}
			told++
			other := ""
			if i < len(s.out) {
				other = s.out[i]
			}
			t.WriteString("+ " + cutChange(s.in[i], other) + "\n")
		}
	}
	t.WriteString("```")
	if more := out + in - told; more > 0 {
		fmt.Fprintf(&t, " and %s more.", countOf(more, "changed line", "changed lines"))
	}
	return t.String()
}

// lineStep is one place where lines differ: at is its line, from 0, in the new version.
type lineStep struct {
	at      int
	out, in []string
}

// lineSteps finds the fewest lines taken out and put in between two versions.
func lineSteps(a, b []string) []lineStep {
	w := len(b) + 1
	same := make([]int32, (len(a)+1)*w) // the most lines the two have in common, from i and j on
	for i := len(a) - 1; i >= 0; i-- {
		for j := len(b) - 1; j >= 0; j-- {
			if a[i] == b[j] {
				same[i*w+j] = same[(i+1)*w+j+1] + 1
			} else {
				same[i*w+j] = max(same[(i+1)*w+j], same[i*w+j+1])
			}
		}
	}
	var out []lineStep
	i, j := 0, 0
	for i < len(a) || j < len(b) {
		if i < len(a) && j < len(b) && a[i] == b[j] {
			i, j = i+1, j+1
			continue
		}
		s := lineStep{at: j}
		for i < len(a) || j < len(b) {
			if i < len(a) && j < len(b) && a[i] == b[j] {
				break
			}
			if j >= len(b) || i < len(a) && same[(i+1)*w+j] >= same[i*w+j+1] {
				s.out = append(s.out, a[i])
				i++
			} else {
				s.in = append(s.in, b[j])
				j++
			}
		}
		out = append(out, s)
	}
	return out
}

// cutChange is a changed line, a long one cut to where it differs from what stands for it in the other version.
func cutChange(s, other string) string {
	s = strings.TrimSuffix(s, "\r")
	if utf8.RuneCountInString(s) <= changeWide {
		return s
	}
	r, o := []rune(s), []rune(other)
	at := 0
	for at < len(r) && at < len(o) && r[at] == o[at] {
		at++
	}
	start := max(min(at-40, len(r)-changeWide), 0)
	end := min(start+changeWide, len(r))
	out := string(r[start:end])
	if start > 0 {
		out = "…" + out
	}
	if end < len(r) {
		out += "…"
	}
	return out
}
