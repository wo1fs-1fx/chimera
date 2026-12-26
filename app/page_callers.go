package main

// Where a script's mistake is, when it isn't on the line the browser names. A castle's page had a helper,
// `part(geo, mat, …)`, that it called forty times, once with the two the wrong way round. All its model heard was the
// helper's `new THREE.Mesh(geo, mat)`, and it guessed twice (Dec 26 2026). Chrome knows who called it. So it is with a
// name used before it's made (it matters who was in such a hurry, and where it's made) and with one made twice (where
// the first time was).

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// pageCall is one of the page's own lines that an error came through: the function it stands in, "" outside any, and
// its place, counted from 1.
type pageCall struct {
	in        string
	line, col int
}

var stackPlaceRe = regexp.MustCompile(`^\s+at (?:(.*?) \()?(?:.*?)(https?://[^\s()]+):(\d+):(\d+)\)?$`)

// callsOf are the page's own lines an error came through, the innermost first. It goes by the error's own stack, else by
// Chrome's list of the calls (frames): of a file beside a page that runs shut off, which counts as another site's,
// Chrome gives no error, only that list, so a model heard "draw is not a function (`pixel.js`, line 40)" of a file it
// hadn't written and changed something else (Dec 26).
func (l *pageLog) callsOf(stack string, frames []callFrame) []pageCall {
	name := func(s string) string { // "new Boat", "Boat.draw [as tick]", "async start"
		s, _, _ = strings.Cut(s, " [as ")
		s = strings.TrimPrefix(strings.TrimPrefix(s, "async "), "new ")
		if s = s[strings.LastIndex(s, ".")+1:]; !jsNameRe.MatchString(s) {
			return ""
		}
		return s
	}
	var out []pageCall
	for _, row := range strings.Split(stack, "\n") {
		if m := stackPlaceRe.FindStringSubmatch(row); m != nil && l.short(m[2]) == "the page" {
			line, _ := strconv.Atoi(m[3])
			col, _ := strconv.Atoi(m[4])
			out = append(out, pageCall{name(m[1]), line, col})
		}
	}
	if out != nil {
		return out
	}
	for _, f := range frames {
		if l.short(f.URL) == "the page" {
			out = append(out, pageCall{name(f.Function), f.LineNumber + 1, f.ColumnNumber + 1})
		}
	}
	return out
}

var (
	jsNameRe   = regexp.MustCompile(`^[\p{L}_$][\p{L}\p{N}_$]*$`)
	jsWordRe   = regexp.MustCompile(`[\p{L}_$][\p{L}\p{N}_$]*`)
	tooSoonRe  = regexp.MustCompile(`Cannot access '([^']+)' before initialization`)
	twiceRe    = regexp.MustCompile(`Identifier '([^']+)' has already been declared`)
	givesRe    = regexp.MustCompile(`(?:^|[^\w$.])(?:const|let|var)\s+(\{[^}]*\}|\[[^\]]*\]|[\w$]+)\s*(?:=|\bof\b|\bin\b)(.*)`)
	calledOnRe = regexp.MustCompile("in `([^`]+)`, called on line (\\d+)")
)

// calledBy says who called the function an error stands in: ", in `part`, called on line 95", and who called that one,
// where it matters. That's when the line goes by what the function was given and the page calls the function in more than
// one place, so that nobody can tell which; and when a name was used before it's made.
func calledBy(problem string, calls []pageCall, page string) string {
	lines := scriptLines(page)
	if len(calls) == 0 || strings.Contains(problem, "is not defined") || strings.Contains(problem, "Assignment to constant") {
		return ""
	}
	if m := tooSoonRe.FindStringSubmatch(problem); m != nil {
		if n := calls[0].line; n <= len(lines) && len(makes("const|let|class", m[1])(lines[n-1])) > 0 {
			return "" // it's made on the line itself, whoever called
		}
		if i := slices.IndexFunc(calls, func(c pageCall) bool { return c.in == "" }); i > 0 {
			return fmt.Sprintf(", in %s, called on line %d", inlineCode(calls[i-1].in), calls[i].line)
		}
		return ""
	}
	out, about := "", ""
	if n := calls[0].line; n <= len(lines) {
		about = blamed(problem, lines[n-1], calls[0].col)
	}
	for i := 0; i < len(calls)-1 && i < 2; i++ {
		c, by := calls[i], calls[i+1]
		if c.in == "" || by.line == c.line || !goesByWhatItsGiven(lines, c) || len(callsTo(lines, c.in)) < 2 {
			break
		}
		gave := ""
		gave, about = gaveFor(lines, c, by, about)
		out += fmt.Sprintf(", in %s, called on line %d%s", inlineCode(c.in), by.line, gave)
	}
	return out
}

var (
	isNotRe     = regexp.MustCompile(`([\p{L}_$][\p{L}\p{N}_$]*)[^\s]* is not (?:a function|iterable|a constructor)`)
	undefinedRe = regexp.MustCompile(`of undefined \((?:reading|setting) '([^']+)'\)`)
)

// blamed is the name on a line that an error is about: `b` in "b.getWorldPosition is not a function", and in "Cannot read
// properties of undefined (reading 'x')" where the line has b.at.x. "" when it doesn't say.
func blamed(problem, line string, col int) string {
	if m := isNotRe.FindStringSubmatch(problem); m != nil {
		return m[1]
	}
	m := undefinedRe.FindStringSubmatch(problem)
	if m == nil {
		return ""
	}
	// a name, what's read of it on the way, and at last the one that's asked for: Chrome points there, or at the "[" before it
	reads := regexp.MustCompile(`([\p{L}_$][\p{L}\p{N}_$]*)(?:\.[\p{L}\p{N}_$]+|\[[^\[\]]*\])*(?:\.(` + regexp.QuoteMeta(m[1]) + `)(?:[^\p{L}\p{N}_$]|$)|(\[)[^\[\]]*\])`)
	best, near, at := "", len(line)+1, byteAt(line, col)
	for _, k := range reads.FindAllStringSubmatchIndex(line, -1) {
		if d := abs(max(k[4], k[6]) - at); d < near {
			best, near = line[k[2]:k[3]], d
		}
	}
	return best
}

// gaveFor says what a call gave a function for the name an error is about: " with nothing for `col`", " with `{ x: 1 }` for
// `b`". A game's put(list, geo, x, y, …, col) was called without its three sizes, so its colour landed in one of them
// (Dec 26). When what it gave is only a name of its own, that's the one to follow further back.
func gaveFor(lines []string, c, by pageCall, about string) (said, next string) {
	_, takes := parametersOf(lines, c.in, c.line)
	at := slices.IndexFunc(atCommas(takes), func(p string) bool {
		name, _, _ := strings.Cut(p, "=")
		return strings.TrimSpace(name) == about
	})
	gives, ok := givenOn(lines, by, c.in)
	switch {
	case at < 0 || !ok:
		return "", ""
	case at < len(gives):
		g := strings.TrimSpace(gives[at])
		if _, takes := parametersOf(lines, by.in, by.line); by.in != "" && slices.Contains(jsWordRe.FindAllString(withoutWords(takes), -1), g) {
			return "", g
		}
		return fmt.Sprintf(" with %s for %s", inlineCode(capRunes(strings.Join(strings.Fields(g), " "), 80)), inlineCode(about)), ""
	case strings.Contains(atCommas(takes)[at], "="):
		return "", ""
	}
	return " with nothing for " + inlineCode(about), ""
}

// atCommas cuts a list of things at its own commas, not at those inside brackets or words in quotes.
func atCommas(s string) []string {
	var out []string
	depth, from := 0, 0
	bare := withoutWords(s)
	for i := 0; i < len(s); i++ {
		switch bare[i] {
		case '(', '[', '{':
			depth++
		case ')', ']', '}':
			depth--
		case ',':
			if depth == 0 {
				out, from = append(out, s[from:i]), i+1
			}
		}
	}
	if strings.TrimSpace(s[from:]) != "" {
		out = append(out, s[from:])
	}
	return out
}

// givenOn is what a call on a line of the page hands to a function; false when that can't be told ("...all").
func givenOn(lines []string, by pageCall, name string) ([]string, bool) {
	if by.line < 1 || by.line > len(lines) {
		return nil, false
	}
	line := lines[by.line-1]
	at := byteAt(line, by.col)
	m := regexp.MustCompile(`(?:^|[^\w$])` + regexp.QuoteMeta(name) + `\s*\(`).FindStringIndex(withoutWords(line)[max(0, at-1):])
	if m == nil {
		return nil, false
	}
	what, ok := betweenParens(lines, by.line-1, max(0, at-1)+m[1]-1)
	return atCommas(what), ok && !strings.Contains(withoutWords(what), "...")
}

// betweenParens is what stands between a "(" at a place (both counted from 0) and the ")" it closes with, over a few lines at
// most, without the comments at their ends.
func betweenParens(lines []string, i, from int) (string, bool) {
	depth, text := 0, ""
	for k := i; k < len(lines) && k < i+12; k++ {
		s := withoutWords(lines[k])
		if k > i {
			from = 0
		}
		for j := from; j < len(s); j++ {
			switch s[j] {
			case '(':
				depth++
			case ')':
				if depth--; depth == 0 {
					return strings.TrimPrefix(text+lines[k][from:j], "("), true
				}
			}
		}
		text += lines[k][from:max(from, len(strings.TrimRight(s, " ")))] + " "
	}
	return "", false
}

func scriptLines(page string) []string {
	return strings.Split(strings.ReplaceAll(page, "\r\n", "\n"), "\n")
}

// withoutWords is a line of script with its strings and its comment blanked out, as long as it was.
func withoutWords(line string) string {
	return notCodeRe.ReplaceAllStringFunc(line, func(s string) string { return strings.Repeat(" ", len(s)) })
}

// callsTo are the lines (counted from 1) on which a page calls a function by its name, each as often as it does.
func callsTo(lines []string, name string) []int {
	call := regexp.MustCompile(`(^|[^\w$])` + regexp.QuoteMeta(name) + `\s*\(`)
	made := regexp.MustCompile(`function\s*\*?\s*$`)
	method := regexp.MustCompile(`^[^()]*(?:\([^()]*\)[^()]*)*\)\s*\{`)
	var out []int
	for i, line := range lines {
		text := withoutWords(line)
		for from := 0; from < len(text); {
			m := call.FindStringSubmatchIndex(text[from:])
			if m == nil {
				break
			}
			before, after := text[:from+m[3]], text[from+m[1]:]
			if t := strings.TrimSpace(before); !made.MatchString(before) && !(method.MatchString(after) && (t == "" || strings.HasSuffix(t, "}") || strings.HasSuffix(t, "{") || strings.HasSuffix(t, ",") || strings.HasSuffix(t, "async") || strings.HasSuffix(t, "static"))) {
				out = append(out, i+1)
			}
			from += m[1]
		}
	}
	return out
}

// goesByWhatItsGiven tells whether the line a call stands on goes by what its function was given: it holds one of the
// function's own parameters, or something made of one on the way there.
func goesByWhatItsGiven(lines []string, c pageCall) bool {
	if c.line < 1 || c.line > len(lines) {
		return false
	}
	head, takes := parametersOf(lines, c.in, c.line)
	if head < 0 {
		return false
	}
	given := map[string]bool{}
	for _, w := range jsWordRe.FindAllString(withoutWords(takes), -1) {
		given[w] = true
	}
	has := func(s string) bool {
		return slices.ContainsFunc(jsWordRe.FindAllString(withoutWords(s), -1), func(w string) bool { return given[w] })
	}
	for i := head; i < c.line-1; i++ {
		if m := givesRe.FindStringSubmatch(lines[i]); m != nil && has(m[2]) {
			for _, w := range jsWordRe.FindAllString(m[1], -1) {
				given[w] = true
			}
		}
	}
	line := lines[c.line-1]
	if c.line-1 == head { // all on one line: what comes after its parameters
		if i := strings.Index(line, "{"); i >= 0 {
			line = line[i:]
		} else if i := strings.Index(line, "=>"); i >= 0 {
			line = line[i:]
		}
	}
	return has(line)
}

// parametersOf finds where a function of that name begins, at or above a line (counted from 1): the line, counted from
// 0, and what it takes, as it's written there. -1 when it isn't found.
func parametersOf(lines []string, name string, upTo int) (int, string) {
	q := regexp.QuoteMeta(name)
	open := regexp.MustCompile(`(?:function\s*\*?\s*` + q + `\s*|(?:^|[^\w$.])` + q + `\s*[=:]\s*(?:async\s+)?function\b[^(]*|(?:^|[^\w$.])` + q + `\s*[=:]\s*(?:async\s*)?|(?:^|[{},;])\s*(?:async\s+|static\s+|\*\s*)*` + q + `\s*)\(`)
	bare := regexp.MustCompile(`(?:^|[^\w$.])` + q + `\s*[=:]\s*(?:async\s+)?([\p{L}_$][\p{L}\p{N}_$]*)\s*=>`)
	class := regexp.MustCompile(`(?:^|[^\w$.])class\s+` + q + `\b`)
	for i := min(upTo, len(lines)) - 1; i >= 0; i-- {
		s := withoutWords(lines[i])
		if m := bare.FindStringSubmatch(s); m != nil {
			return i, m[1]
		}
		if class.MatchString(s) { // "new Boat(…)": what its constructor is given
			for k := i; k < upTo; k++ {
				if j := strings.Index(withoutWords(lines[k]), "constructor"); j >= 0 {
					if p := strings.Index(lines[k][j:], "("); p >= 0 {
						if w, ok := betweenParens(lines, k, j+p); ok {
							return k, w
						}
					}
				}
			}
			return -1, ""
		}
		for _, m := range open.FindAllStringIndex(s, -1) {
			w, ok := betweenParens(lines, i, m[1]-1)
			if !ok {
				continue
			}
			// "part(…);" looks as a method's head does: that one has its body after it
			if !strings.ContainsAny(s[m[0]:m[1]], "=:") && !strings.Contains(s[m[0]:m[1]], "function") && !bodyFollows(lines, i, m[1]-1) {
				continue
			}
			return i, w
		}
	}
	return -1, ""
}

// bodyFollows tells whether a "{" comes right after the bracket that opens at a place closes.
func bodyFollows(lines []string, i, from int) bool {
	depth := 0
	for k := i; k < len(lines) && k < i+12; k++ {
		s := withoutWords(lines[k])
		for j := from; j < len(s); j++ {
			switch {
			case s[j] == '(':
				depth++
			case s[j] == ')':
				depth--
			case depth == 0 && s[j] == '{':
				return true
			case depth == 0 && s[j] != ' ' && s[j] != '\t':
				return false
			}
		}
		from = 0
	}
	return false
}

// callersLines are the lines an error's callers stand on, as they are, each with the head of what it calls: ". Line 95 is
// `part(wetRock, rockMass(9, 20), 0)`: look at what it gives `part(geo, mat, x, y, z)`". n is the error's own line.
func callersLines(problem string, lines []string, n int) string {
	out, soon := "", tooSoonRe.MatchString(problem)
	for _, m := range calledOnRe.FindAllStringSubmatch(problem, 2) {
		by, _ := strconv.Atoi(m[2])
		if by < 1 || by > len(lines) || strings.TrimSpace(lines[by-1]) == "" {
			break
		}
		out += fmt.Sprintf(". Line %d is %s", by, inlineCode(clipLine(lines[by-1], 0)))
		if !soon {
			_, takes := parametersOf(lines, m[1], n)
			out += ": look at what it gives " + inlineCode(clipLine(m[1]+"("+strings.Join(strings.Fields(takes), " ")+")", 0))
		}
		n = by
	}
	return out
}

// makes finds the places in a line of script where a name is made: `const boat = …`, `let a = f(1, 2), boat`,
// `const { boat } = …`, `class boat`.
func makes(kinds, name string) func(line string) []int {
	q, edge := regexp.QuoteMeta(name), `(?:^|[^\p{L}\p{N}_$.])`
	first := regexp.MustCompile(edge + `(?:` + kinds + `)\s+(?:` + q + `(?:[^\p{L}\p{N}_$]|$)|[\[{][^=;]*?` + edge + q + `(?:[^\p{L}\p{N}_$:]|$))`)
	later := regexp.MustCompile(edge + `(?:` + kinds + `)\s[^;]*?,\s*` + q + `\s*(?:[=,;]|$)`)
	return func(line string) (at []int) {
		line = withoutWords(line)
		for _, m := range first.FindAllStringIndex(line, -1) {
			at = append(at, m[0])
		}
		for n := ""; n != line; { // what's in brackets isn't made there
			n, line = line, bracketsRe.ReplaceAllStringFunc(line, func(s string) string { return strings.Repeat(" ", len(s)) })
		}
		for _, m := range later.FindAllStringIndex(line, -1) {
			at = append(at, m[0])
		}
		return at
	}
}

var bracketsRe = regexp.MustCompile(`\([^()\[\]{}]*\)|\[[^()\[\]{}]*\]|\{[^()\[\]{}]*\}`)

// whereItsMade says of a name used too early on which line it's made, and of one made twice where the first time was: ""
// for any other error. n is the error's line, counted from 1.
func whereItsMade(problem string, lines []string, n int) string {
	if m := tooSoonRe.FindStringSubmatch(problem); m != nil {
		first := n // the line that was in too great a hurry: the caller's, when there is one
		if by := calledOnRe.FindStringSubmatch(problem); by != nil {
			first, _ = strconv.Atoi(by[2])
		}
		made := makes("const|let|class", m[1])
		if len(made(lines[n-1])) > 0 {
			return fmt.Sprintf(". %s is only being made on that very line, so it can't be used there yet", inlineCode(m[1]))
		}
		for i := max(first, 1) - 1; i < len(lines); i++ {
			if len(made(lines[i])) > 0 {
				return fmt.Sprintf(". %s is made only after that, on line %d: %s", inlineCode(m[1]), i+1, inlineCode(clipLine(lines[i], 0)))
			}
		}
		return ""
	}
	if m := twiceRe.FindStringSubmatch(problem); m != nil {
		if i := madeFirst(lines, m[1], n-1); i >= 0 {
			return fmt.Sprintf(". %s is there already, from line %d: %s", inlineCode(m[1]), i+1, inlineCode(clipLine(lines[i], 0)))
		}
	}
	return ""
}

// madeFirst is the line (counted from 0) that makes a name in the same stretch of a script as line at does, or gives it
// to the function at stands in; -1 when it isn't found.
func madeFirst(lines []string, name string, at int) int {
	made := makes("const|let|var|class|function\\s*\\*?", name)
	depth := 0
	for i := at; i >= 0; i-- {
		s := withoutWords(lines[i])
		if i == at {
			s = s[:max(0, strings.Index(s, name))]
		}
		here := made(s)
		for k := len(s) - 1; k >= 0; k-- {
			switch {
			case depth == 0 && slices.Contains(here, k):
				return i
			case s[k] == '}':
				depth++
			case s[k] == '{' && depth > 0:
				depth--
			case s[k] == '{': // where the stretch begins: with what its function is given
				return givenBefore(lines, name, i, k)
			}
		}
	}
	return -1
}

var noFunctionRe = regexp.MustCompile(`(?:^|[^\w$.])(?:if|for|while|switch)\s*$`)

// givenBefore is the line on which the function whose body opens at a place (both counted from 0) is given a name; -1
// when it's no function's body, or isn't given it.
func givenBefore(lines []string, name string, i, k int) int {
	word := regexp.MustCompile(`(?:^|[^\p{L}\p{N}_$.])` + regexp.QuoteMeta(name) + `(?:[^\p{L}\p{N}_$:]|$)`)
	depth, found := 0, -1
	for l := i; l >= 0 && l > i-12; l-- {
		s := withoutWords(lines[l])
		if l == i {
			s = strings.TrimSuffix(strings.TrimSpace(s[:k]), "=>")
		}
		for j := len(s) - 1; j >= 0; j-- {
			switch {
			case s[j] == ')':
				depth++
			case s[j] == '(':
				if depth--; depth == 0 {
					if noFunctionRe.MatchString(s[:j]) {
						return -1
					}
					if word.MatchString(s[j:]) {
						return l
					}
					return found
				}
			case depth == 0 && s[j] != ' ' && s[j] != '\t':
				return -1
			}
		}
		if word.MatchString(s) {
			found = l
		}
	}
	return -1
}
