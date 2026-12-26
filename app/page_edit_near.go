package main

// Edits of a page that are right but for a slip (Dec 26 2026). When a reply's edits don't fit, its model is asked for the
// whole page: seven minutes on a small computer, and whatever it changes besides. Of thirteen replies that ended so on
// Dec 25, all by the better models here, six held edits that could mean only one thing. Two of six edits each had closed some
// with "======= END", and one had a ======= too many. Two gave an edit whose new lines the page had already, beside others
// that fit. One had left out a line among the fourteen it found, one it didn't change.

import (
	"regexp"
	"slices"
	"strings"
)

var (
	findMarkRe  = regexp.MustCompile(`^([ \t]*<{5,}[ \t]*)(?i:FIND|AFTER|SEARCH)\b`)
	splitMarkRe = regexp.MustCompile(`^[ \t]*={5,}[ \t]*$`)
	endMarkRe   = regexp.MustCompile(`^[ \t]*(?:>{5,}[ \t]*(?i:END|REPLACE)\b.*|>{3,}[ \t]*(?i:END|REPLACE|FIND|AFTER|SEARCH)[ \t]*|={5,}[ \t]*(?i:END|REPLACE)[ \t]*)$`)
	bareMarkRe  = regexp.MustCompile(`^[ \t]*<*[ \t]*(?i:(FIND|AFTER|SEARCH))[ \t]*:?[ \t]*$`) // an opener without its <<<<<<<, or with too few of them
	searchRe    = regexp.MustCompile(`(?i)SEARCH`)
	endAskedRe  = regexp.MustCompile(`^[ \t]*>{5,}[ \t]*(?i:END)\b`)
)

// evenMarks is a reply with its edits' markers as they're asked for where a model wrote others in their places that can
// mean only them: SEARCH for FIND, REPLACE for END, "======= END", ">>>>>>> FIND" at an edit's end, "<<< FIND" or a bare
// "FIND:" before the rest of an edit, and a ======= too many right before the end. (The last three but one are small
// models': on Dec 26 one of 9 billion parameters ended nine edits of eleven with ">>>>>>> FIND".) A reply that holds a
// whole page stays as it is: which of the two counts is for others to say (applyPageEdits).
func evenMarks(reply string) string {
	if !strings.Contains(reply, "=====") {
		return reply
	}
	if _, _, _, page := pageBlock(reply); page {
		return reply
	}
	var out []string
	in, spare := 0, 0 // 1 among what an edit finds, 2 among its new lines; how many ======= stand last in them
	lines := strings.Split(strings.ReplaceAll(reply, "\r\n", "\n"), "\n")
	for i, l := range lines {
		if m := bareMarkRe.FindStringSubmatch(l); in == 0 && m != nil && !findMarkRe.MatchString(l) && restOfEdit(lines[i+1:]) {
			l = "<<<<<<< " + strings.ToUpper(m[1])
		}
		switch {
		case findMarkRe.MatchString(l):
			if m := findMarkRe.FindString(l); searchRe.MatchString(m) {
				l = searchRe.ReplaceAllString(m, "FIND") + l[len(m):]
			}
			in, spare = 1, 0
		case in == 1 && splitMarkRe.MatchString(l):
			in = 2
		case in == 2 && splitMarkRe.MatchString(l):
			spare++
		case in == 2 && endMarkRe.MatchString(l):
			for ; spare > 0; spare-- {
				i := len(out) - 1
				for ; !splitMarkRe.MatchString(out[i]); i-- { // (blank lines)
				}
				out = slices.Delete(out, i, i+1)
			}
			if !endAskedRe.MatchString(l) {
				l = ">>>>>>> END"
			}
			in = 0
		case in == 2 && strings.TrimSpace(l) != "":
			spare = 0
		}
		out = append(out, l)
	}
	return strings.Join(out, "\n")
}

// restOfEdit says whether lines begin with all of an edit that stands after its opener: a line of =======, then an end,
// and no other opener before that.
func restOfEdit(lines []string) bool {
	split := false
	for _, l := range lines {
		switch {
		case findMarkRe.MatchString(l) || bareMarkRe.MatchString(l):
			return false
		case splitMarkRe.MatchString(l):
			split = true
		case endMarkRe.MatchString(l):
			return split
		}
	}
	return false
}

// tells says whether a line says enough to know its place by: not a bracket, a tag's end or a blank one.
func tells(l string) bool {
	n := 0
	for i := range len(l) {
		if nameRune(l[i]) {
			n++
		}
	}
	return n >= 6
}

// madeAlready says whether an edit's new lines stand on the page as they are, together, for an edit whose own lines
// aren't on it: the change was made before. Two lines or one long one, since a short one may stand there for something else.
func madeAlready(lines, repl []string) bool {
	n, long := 0, false
	for _, l := range repl {
		if l = strings.TrimSpace(l); tells(l) {
			n, long = n+1, long || len(l) >= 24
		}
	}
	return (n > 1 || long) && len(findLines(lines, repl, strings.Trim)) > 0
}

// row is a line that isn't blank, evened, and where it stands.
type row struct {
	s  string
	at int
}

func rowsOf(lines []string) (out []row) {
	for i, l := range lines {
		if s := evenSpaces(l); s != "" {
			out = append(out, row{s, i})
		}
	}
	return out
}

// commonRows is the longest run of lines two texts share in the same order, each by its places in them.
func commonRows(a, b []row, only func(string) bool) (out [][2]int) {
	w := make([][]int, len(a)+1)
	for i := range w {
		w[i] = make([]int, len(b)+1)
	}
	same := func(i, j int) bool { return a[i].s == b[j].s && (only == nil || only(a[i].s)) }
	for i := len(a) - 1; i >= 0; i-- {
		for j := len(b) - 1; j >= 0; j-- {
			if w[i][j] = max(w[i+1][j], w[i][j+1]); same(i, j) {
				w[i][j] = max(w[i][j], w[i+1][j+1]+1)
			}
		}
	}
	for i, j := 0, 0; i < len(a) && j < len(b); {
		switch {
		case same(i, j) && w[i][j] == w[i+1][j+1]+1:
			out = append(out, [2]int{i, j})
			i, j = i+1, j+1
		case w[i+1][j] >= w[i][j+1]:
			i++
		default:
			j++
		}
	}
	return out
}

// carriedMost is how many lines of the page an edit may leave out among those it finds.
const carriedMost = 3

// carried puts in an edit whose lines aren't together on the page as it gives them, because it left one out, or has one
// wrong that it doesn't change. Most of them have to stand in one place, in their order. What it takes out has to be
// there as it says, with nothing it doesn't know of in between, and what it adds goes beside a line of its own that is
// there. The page's other lines stay as they are.
func carried(lines, find, repl []string) (string, bool) {
	f, r, p := rowsOf(find), rowsOf(repl), rowsOf(lines)
	var telling []string
	for _, x := range f {
		if tells(x.s) {
			telling = append(telling, x.s)
		}
	}
	if len(f)*len(r) > 1<<20 {
		return "", false
	}
	// Where most of its lines stand: at[i] is the page's row that line i of f is, or -1.
	var at []int
	for from := range p {
		if !slices.Contains(telling[:min(3, len(telling))], p[from].s) {
			continue
		}
		in := commonRows(f, p[from:min(len(p), from+len(f)+carriedMost)], tells)
		if 10*len(in) < 7*len(telling) || len(in) < 2 {
			continue
		}
		now := make([]int, len(f))
		for i := range now {
			now[i] = -1
		}
		for _, k := range in {
			now[k[0]] = from + k[1]
		}
		if at == nil {
			at = now
		}
		for i := range now {
			if now[i] >= 0 && at[i] >= 0 && now[i] != at[i] {
				return "", false // two places it may mean
			}
		}
	}
	if at == nil {
		return "", false
	}
	for i := 1; i < len(f); i++ { // a bracket is the one right after a line that tells, or right before one
		if at[i] < 0 && at[i-1] >= 0 && at[i-1]+1 < len(p) && p[at[i-1]+1].s == f[i].s && !slices.Contains(at, at[i-1]+1) {
			at[i] = at[i-1] + 1
		}
	}
	for i := len(f) - 2; i >= 0; i-- {
		if at[i] < 0 && at[i+1] > 0 && p[at[i+1]-1].s == f[i].s && !slices.Contains(at, at[i+1]-1) {
			at[i] = at[i+1] - 1
		}
	}
	// What it changes, between the lines it keeps, from the last one on so that places stay right.
	kept := append(append([][2]int{{-1, -1}}, commonRows(f, r, nil)...), [2]int{len(f), len(r)})
	line := func(i int) int { return p[at[i]].at }
	out := slices.Clone(lines)
	for n := len(kept) - 1; n > 0; n-- {
		a, b := kept[n-1], kept[n]
		if b[0]-a[0] == 1 && b[1]-a[1] == 1 {
			continue
		}
		var add []string
		if b[1]-a[1] > 1 {
			add = repl[r[a[1]+1].at : r[b[1]-1].at+1]
		}
		switch first, last := a[0]+1, b[0]-1; {
		case last >= first:
			for i := first; i <= last; i++ {
				if at[i] < 0 || at[i] != at[first]+i-first {
					return "", false
				}
			}
			from, to := line(first), line(last)+1
			out = slices.Concat(out[:from], reindented(add, []string{find[f[first].at]}, lines[from:from+1]), out[to:])
		case a[0] >= 0 && at[a[0]] >= 0:
			i := line(a[0])
			out = slices.Concat(out[:i+1], reindented(add, []string{find[f[a[0]].at]}, lines[i:i+1]), out[i+1:])
		case b[0] < len(f) && at[b[0]] >= 0:
			i := line(b[0])
			out = slices.Concat(out[:i], reindented(add, []string{find[f[b[0]].at]}, lines[i:i+1]), out[i:])
		default:
			return "", false
		}
	}
	return strings.Join(out, "\n"), true
}

// putBetween puts in an edit that only adds lines, whatever else it quotes wrong, when the two lines they go between stand
// together in one place of the page. A small model quoted the end of its game from memory, "requestAnimationFrame(gameLoop);"
// for "gameLoop();" right before </script> and </body>. It was asked for the whole page instead, and wrote 20,000
// characters again for three new lines (Dec 26 2026).
func putBetween(lines, find, repl []string) (string, bool) {
	f, r, p := rowsOf(find), rowsOf(repl), rowsOf(lines)
	if len(r) <= len(f) {
		return "", false
	}
	same := func(a, b row) bool { return a.s == b.s }
	k := 0 // how many of its lines stand before the new ones
	for k < len(f) && same(f[k], r[k]) {
		k++
	}
	for k = min(k, len(f)-1); k > 0 && !slices.EqualFunc(f[k:], r[len(r)-len(f)+k:], same); k-- {
	}
	if k < 1 || !tells(f[k-1].s) && !tells(f[k].s) {
		return "", false
	}
	at := -1
	for i := 1; i < len(p); i++ {
		if same(p[i-1], f[k-1]) && same(p[i], f[k]) {
			if at >= 0 {
				return "", false // two places it may mean
			}
			at = p[i-1].at
		}
	}
	if at < 0 {
		return "", false
	}
	add := repl[r[k].at : r[len(r)-len(f)+k-1].at+1]
	return strings.Join(slices.Concat(lines[:at+1], reindented(add, []string{find[f[k-1].at]}, lines[at:at+1]), lines[at+1:]), "\n"), true
}
