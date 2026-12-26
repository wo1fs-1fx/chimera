package main

// Why a thing never happened (twins_try.go). In a crypt a heavy door opens after the third wave, and whoever walks through
// it has won: `if (!this.door.opening && p.z < -(HALL_Z - 0.6) && Math.abs(p.x) < 2.2 && this.door.open > 0.9) this.win();`.
// But a door that has opened is "opening" for good, so nobody can ever win. Remus followed a check through that line three
// times, quoted it without its first part each time, wrote that it holds once somebody has gone far enough, and took the
// check back (Dec 26 2026).
//
// Nobody has to read for that. A check that came out wrong runs once more, on a page in which every condition on the way to
// the lines that would have made it come right tells how often it was come to, whether it held, and what each part of it
// gave when it was nearest to holding: "`!this.door.opening` was false, as it was every time". It's still the page's own
// code that runs: a condition is handed on as it came out.

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

const (
	whyWays   = 4     // places in the page it tells of,
	whyPlaces = 40    // conditions and lines that are looked at for that,
	whyDeep   = 2     // functions it goes back through, from a line to who calls it to who calls that,
	whyParts  = 6     // parts of a condition it tells of,
	whyTells  = 1_800 // and characters in all
)

// gate is a condition on the way to a place in the page: an `if` that the place stands under, or one that leads away before
// it (turns): `if (paused) return;`, or the `if` whose `else` it stands under.
type gate struct {
	from, to int
	turns    bool
	made     [][]way // for each part of it that speaks of one thing, the ways to the lines that make it stand in the way
}

// way is how a page comes to a place in its script, from the function it's in: past which conditions, the nearest first.
type way struct {
	at, stmt int    // the place, and where its statement begins
	end      int    // and ends, when it does nothing but set one thing (0: it does something else)
	thing    string // that thing, as it's called there: this.fuel
	alone    bool   // that's a statement among others, so another can go before it
	gates    []gate //
	fn       string // the function's name ("": none, or it has no name)
	calls    []way  // the ways to where that is called
	against  bool   // what's set there is the contrary of what a check wants
}

// script is a page read for that: its text, the same with spaces for all that isn't a script's own code (words and
// comments too), and the same with only the comments gone.
type script struct{ page, code, said string }

func scriptOf(page string) script {
	code, said := []byte(strings.Repeat(" ", len(page))), []byte(strings.Repeat(" ", len(page)))
	for _, m := range inlineScriptRe.FindAllStringSubmatchIndex(page, -1) {
		attrs, body := page[m[4]:m[5]], page[m[6]:m[7]]
		if t := scriptTypeRe.FindStringSubmatch(attrs); scriptSrcRe.MatchString(attrs) || t != nil && t[1] != "" && !strings.EqualFold(t[1], "module") && !strings.Contains(strings.ToLower(t[1]), "javascript") {
			continue
		}
		copy(code[m[6]:], blankScript(body))
		copy(said[m[6]:], jsQuotedRe.ReplaceAllStringFunc(body, func(s string) string {
			if s[0] != '/' {
				return s
			}
			return strings.Repeat(" ", len(s))
		}))
	}
	return script{page, string(code), string(said)}
}

// ---------- reading backwards ----------

// opens is where the bracket was opened that closes at i, shuts where the one closes that opens at i, inside the nearest
// one before i that's still open there; -1 when there's none.
func (s script) opens(i int) int {
	for n := 0; i >= 0; i-- {
		if strings.IndexByte(")]}", s.code[i]) >= 0 {
			n++
		} else if strings.IndexByte("([{", s.code[i]) >= 0 {
			if n--; n == 0 {
				return i
			}
		}
	}
	return -1
}

func (s script) shuts(i int) int {
	for n := 0; i < len(s.code); i++ {
		if strings.IndexByte("([{", s.code[i]) >= 0 {
			n++
		} else if strings.IndexByte(")]}", s.code[i]) >= 0 {
			if n--; n == 0 {
				return i
			}
		}
	}
	return -1
}

func (s script) inside(i int) int {
	for i--; i >= 0; i-- {
		if strings.IndexByte(")]}", s.code[i]) >= 0 {
			if i = s.opens(i); i < 0 {
				return -1
			}
		} else if strings.IndexByte("([{", s.code[i]) >= 0 {
			return i
		}
	}
	return -1
}

// last is the last character before i that isn't a space, next the first from i on.
func (s script) last(i int) int {
	for i--; i >= 0 && strings.IndexByte(" \t\r\n", s.code[i]) >= 0; i-- {
	}
	return i
}

func (s script) next(i int) int {
	for ; i < len(s.code) && strings.IndexByte(" \t\r\n", s.code[i]) >= 0; i++ {
	}
	return i
}

func inWord(c byte) bool {
	return c == '_' || c == '$' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}

// word is the name or word that ends right before i, and where it begins.
func (s script) word(i int) (string, int) {
	end := s.last(i) + 1
	from := end
	for from > 0 && inWord(s.code[from-1]) {
		from--
	}
	return s.code[from:end], from
}

// begins is where the statement begins that the place i stands in. Scripts without semicolons end one with the line.
func (s script) begins(i int) int {
	from := 0
back:
	for j := i - 1; j >= 0; j-- {
		switch c := s.code[j]; {
		case c == ')' || c == ']':
			head, _, _ := s.headAt(j)
			o := s.opens(j)
			if o < 0 || head != "" {
				from = j + 1
				break back
			}
			j = o
		case c == '}' && strings.IndexByte(",.=)]?:&|+-*/%<>;", s.code[min(s.next(j+1), len(s.code)-1)]) >= 0: // const { a, b } = c, d = { e: 1 }, f
			if j = s.opens(j); j < 0 {
				from = i
				break back
			}
		case strings.IndexByte(";{}([", c) >= 0, c == '>' && j > 0 && s.code[j-1] == '=':
			from = j + 1
			break back
		case c == '\n':
			p, n := s.last(j), s.next(j)
			if p >= 0 && (inWord(s.code[p]) || strings.IndexByte(")]", s.code[p]) >= 0) && n < len(s.code) && (inWord(s.code[n]) || strings.IndexByte("([", s.code[n]) >= 0) {
				if w, _ := s.word(p + 1); !slices.Contains([]string{"else", "return", "case", "do", "in", "of", "const", "let", "var"}, w) {
					from = j + 1
					break back
				}
			}
		case (c == 'e' || c == 'o') && !inWord(s.code[j+1]):
			if w, at := s.word(j + 1); (w == "else" || w == "do") && s.last(j+1) == j && (at == 0 || s.code[at-1] != '.') {
				from = j + 1
				break back
			}
		}
	}
	return min(s.next(from), i)
}

// headAt is the head that ends with the bracket at i: that of an if, a for or a while, where it begins, and where its
// bracket opens ("": there's none).
func (s script) headAt(i int) (head string, at, open int) {
	if i < 0 || s.code[i] != ')' {
		return "", -1, -1
	}
	if open = s.opens(i); open >= 0 {
		if head, at = s.word(open); slices.Contains([]string{"if", "for", "while", "switch", "with"}, head) {
			return head, at, open
		}
	}
	return "", -1, -1
}

// ---------- the way to a place ----------

// atOnceRe are the calls that run what they're given there and then, so what stands round them counts for it as well.
var atOnceRe = regexp.MustCompile(`^(?:forEach|some|every|map|filter|find|findIndex|findLast|reduce|flatMap|sort|traverse|from)$`)

// wayTo reads the way to a place back to the function it's in, and from there to where that's called, deep times.
func (s script) wayTo(place, deep int) way {
	w := way{at: place, stmt: s.begins(place)}
	first := true
	if at := s.andBefore(w.stmt, place); at > 0 { // hit && lives--
		w.gates, first = append(w.gates, gate{from: w.stmt, to: at}), false
	}
	for at := w.stmt; ; {
		i := s.last(at)
		if i < 0 {
			return w
		}
		if head, h, o := s.headAt(i); head != "" { // of an `if`, a `for` or a `while` without a block
			if head == "if" {
				w.gates = append(w.gates, gate{from: o + 1, to: i})
			}
			at, first = h, false
			continue
		}
		if head, e := s.word(at); head == "do" {
			at, first = e, false
			continue
		} else if head == "else" {
			k := s.last(e)
			if k < 0 {
				return w
			}
			if s.code[k] == '}' {
				k = s.last(s.opens(k))
			} else {
				k = s.last(s.begins(k))
			}
			head, h, o := s.headAt(k)
			if head != "if" {
				return w
			}
			w.gates = append(w.gates, gate{from: o + 1, to: k, turns: true})
			at, first = h, false
			continue
		}
		o := s.inside(at)
		if arrow := s.code[i] == '>' && i > 0 && s.code[i-1] == '='; arrow || o >= 0 && s.code[o] == '{' {
			if !arrow {
				w.gates = append(w.gates, s.turnsBack(o+1, at)...)
				i = s.last(o)
			}
			if i < 0 {
				return w
			}
			fn, from, is := s.functionAt(i)
			if is {
				if w.alone = w.alone || first && !arrow; from >= 0 { // it runs there and then
					at, first = s.begins(from), false
					continue
				}
				if w.fn = fn; fn != "" && deep > 0 {
					for _, c := range s.callsOf(fn, 3) {
						w.calls = append(w.calls, s.wayTo(c, deep-1))
					}
				}
				return w
			}
			head, h := s.word(o)
			if s.code[i] == ')' {
				head, h = s.word(s.opens(i))
			}
			switch head {
			case "if", "else", "for", "while", "switch", "try", "do", "catch", "finally":
				w.alone, first = w.alone || first && head != "switch", false
				if at = o; s.code[i] != ')' && head != "else" {
					at = h
				} // (an `if` or an `else` is seen to in the next round)
				if head != "if" && s.code[i] == ')' {
					at = h
				}
			default: // an object that's written down there
				at, first = s.begins(o), false
			}
			continue
		}
		if o < 0 {
			return w // at the top of the script
		}
		at, first = s.begins(o), false // in a bracket, a call or a list
		if and := s.andBefore(at, o); and > 0 {
			w.gates = append(w.gates, gate{from: at, to: and})
		}
	}
}

// andBefore is where the last && stands that has to be passed from the beginning of a statement to a place in it, when it
// holds nothing before that but such a condition; else -1.
func (s script) andBefore(from, to int) int {
	at := -1
	for i := from; i < to; i++ {
		if strings.IndexByte("([{", s.code[i]) >= 0 {
			if i = s.shuts(i); i < 0 || i >= to {
				return at // (it stands in a bracket of its own)
			}
		} else if strings.HasPrefix(s.code[i:to], "&&") {
			at = i
			i++
		} else if strings.IndexByte("?:,", s.code[i]) >= 0 || strings.HasPrefix(s.code[i:to], "||") || strings.HasPrefix(s.code[i:to], "return") {
			return -1
		}
	}
	if at > 0 && changesRe.MatchString(s.code[from:at]) {
		return -1
	}
	return at
}

// functionAt says of what stands before a block, or before what an arrow gives, that it's the head of a function that ends
// at i: its name, and for one that a call like forEach runs there and then where that call stands (else -1).
func (s script) functionAt(i int) (name string, from int, is bool) {
	head := i + 1
	if s.code[i] == '>' && i > 0 && s.code[i-1] == '=' {
		if head = s.last(i-1) + 1; head > 0 && s.code[head-1] == ')' {
			head = s.opens(head - 1)
		} else {
			_, head = s.word(head)
		}
	} else if s.code[i] == ')' {
		o := s.opens(i)
		w, at := s.word(o)
		if slices.Contains([]string{"if", "for", "while", "switch", "with", "catch", ""}, w) {
			return "", -1, false
		}
		if w != "function" { // function win() {, or a method's win() {
			return w, -1, true
		}
		head = at
	} else {
		return "", -1, false
	}
	if w, at := s.word(head); w == "async" {
		head = at
	}
	p := s.last(head)
	if p < 0 {
		return "", -1, true
	}
	switch s.code[p] {
	case '=', ':': // const win = () => {, win: () => {
		name, _ = s.word(p)
	case '(', ',':
		if o := s.inside(head); o >= 0 && s.code[o] == '(' {
			if call, at := s.word(o); atOnceRe.MatchString(call) {
				return "", at, true
			}
		}
	}
	return name, -1, true
}

var leavesRe = regexp.MustCompile(`^(?:return|continue|break|throw)\b`)

// turnsBack are the ifs between from and to that lead away from there, each of them on its own: `if (paused) return;`.
func (s script) turnsBack(from, to int) (all []gate) {
	for i := from; i < to; i++ {
		c := s.code[i]
		if strings.IndexByte("([{", c) >= 0 {
			if i = s.shuts(i); i < 0 {
				return all
			}
			continue
		}
		if c != 'i' || !strings.HasPrefix(s.code[i:], "if") || i > 0 && (inWord(s.code[i-1]) || s.code[i-1] == '.') || i+2 < len(s.code) && inWord(s.code[i+2]) {
			continue
		}
		o := s.next(i + 2)
		if o >= to || s.code[o] != '(' {
			continue
		}
		e := s.shuts(o)
		if e < 0 {
			return all
		}
		does := s.next(e + 1)
		leaves := leavesRe.MatchString(s.code[does:])
		if i = e; does < to && s.code[does] == '{' {
			end := s.shuts(does)
			if end < 0 {
				return all
			}
			for j := does + 1; j < end && !leaves; j++ {
				if strings.IndexByte("([{", s.code[j]) >= 0 {
					if j = s.shuts(j); j < 0 {
						return all
					}
				} else if !inWord(s.code[j-1]) && leavesRe.MatchString(s.code[j:]) {
					head, _, _ := s.headAt(s.last(j))
					w, _ := s.word(j)
					leaves = head == "" && w != "else" // (else it leaves only now and then)
				}
			}
			i = end
		}
		if leaves && i < to {
			all = slices.Insert(all, 0, gate{from: o + 1, to: e, turns: true})
		}
	}
	return all
}

// callsOf are the first places where a function of that name is called, most of them.
func (s script) callsOf(fn string, most int) (all []int) {
	re, err := regexp.Compile(`(?:^|[^\w$])(` + regexp.QuoteMeta(fn) + `)\s*\(`)
	if err != nil {
		return nil
	}
	for _, m := range re.FindAllStringSubmatchIndex(s.code, -1) {
		if e := s.shuts(m[1] - 1); e < 0 || s.next(e+1) < len(s.code) && s.code[s.next(e+1)] == '{' { // where it's made
			continue
		}
		if all = append(all, m[2]); len(all) == most {
			break
		}
	}
	return all
}

// ---------- which places ----------

// whySets are the places in a page's functions that set what a check's condition goes by, those that would have brought
// what it wants before the others: of `state === "won"` the line that says "won", of `door.open` one that says true. least
// is how well they have to go with it (wantedOf).
func (s script) whySets(wants string, least int) (all []int) {
	wants = s.spelled(wants)
	for _, name := range whyNames(blankScript(wants)) {
		re := setRe(name)
		if re == nil {
			continue
		}
		wanted := wantedOf(wants, name)
		var best []int
		most := least
		for _, m := range re.FindAllStringIndex(s.code, -1) {
			at := m[0]
			for at < m[1]-1 && !inWord(s.code[at]) {
				at++
			}
			is := s.said[at:min(len(s.said), at+160)]
			if i := strings.IndexAny(s.code[at:at+len(is)], ";\n"); i >= 0 {
				is = is[:i]
			}
			if n := wanted(is); n >= most && s.inFunction(at) {
				if n > most {
					best, most = nil, n
				}
				if len(best) < 3 {
					best = append(best, at)
				}
			}
		}
		for _, at := range best {
			if !slices.Contains(all, at) {
				all = append(all, at)
			}
		}
	}
	return all
}

var (
	setsWordRe = regexp.MustCompile("[^=]=\\s*(\"[^\"]*\"|'[^']*'|`[^`]*`)")
	setsBoolRe = regexp.MustCompile(`[^=]=\s*(true|false|!0|!1)\b`)
	stepsRe    = regexp.MustCompile(`\+\+|--|[-+*/]=|\.push\(|\.splice\(|\.pop\(|\.shift\(`)
)

// wantedOf says how well a line that sets a thing goes with what a condition wants of it: 0, that isn't it, to 3.
func wantedOf(wants, name string) func(is string) int {
	word, no := "", false
	if m := regexp.MustCompile("(!\\s*)?(?:^|[^\\w$.])" + regexp.QuoteMeta(name) + "\\s*(?:(===?|!==?)\\s*(\"[^\"]*\"|'[^']*'|true\\b|false\\b)|($|[^<>=!.\\[\\w\\s*/%+-]|&&|\\|\\|))").FindStringSubmatchIndex(wants); m != nil {
		at := func(i int) string {
			if m[2*i] < 0 {
				return ""
			}
			return wants[m[2*i]:m[2*i+1]]
		}
		before := strings.TrimRight(wants[:strings.Index(wants[m[0]:], name)+m[0]], " ")
		no = strings.HasSuffix(before, "!") && !strings.HasSuffix(before, "!!")
		if strings.HasPrefix(at(2), "!") {
			no = !no
		}
		switch v := at(3); v {
		case "":
		case "true", "false":
			no = no != (v == "false")
		default:
			word = v[1 : len(v)-1]
		}
	}
	return func(is string) int {
		if m := setsWordRe.FindStringSubmatch(is); m != nil {
			switch has := m[1][1:len(m[1])-1] == word; {
			case word == "":
				return 1
			case has != no:
				return 3
			}
			return 0
		}
		if m := setsBoolRe.FindStringSubmatch(is); m != nil {
			if on := m[1] == "true" || m[1] == "!0"; on == no {
				return 0
			}
			return 3
		}
		if stepsRe.MatchString(is) {
			return 2
		}
		return 1
	}
}

func (s script) inFunction(at int) bool {
	for o := s.inside(at); o >= 0; o = s.inside(o) {
		if s.code[o] == '{' {
			if i := s.last(o); i >= 0 {
				if _, _, is := s.functionAt(i); is {
					return true
				}
			}
		}
	}
	return false
}

// spelled is a condition with what the page's own functions in it give: `allDown()` is about the crates and the door.
func (s script) spelled(wants string) string {
	all, from, had := wants, 0, map[string]bool{}
	for range 2 { // getBlock(x, y, z) is BLOCKS[at(x, y, z)].name, and at looks into the blocks
		next := len(all)
		for _, m := range callRe.FindAllStringSubmatch(blankScript(all[from:]), -1) {
			if had[m[1]] || m[3] != "" {
				continue
			}
			had[m[1]] = true
			if body := s.does(m[1]); body != "" && len(body) < 600 {
				all += "\n" + body
			}
		}
		from = next
	}
	return all
}

// inIts puts into a condition of a check what its own names stand for there: with `const g1 = gas;`, `g1 < 80` is about gas.
func inIts(wants, code string) string {
	c := script{code: blankScript(code)}
	stands := func(name string) string {
		m := regexp.MustCompile(`(?:^|[^\w$.])(?:const|let|var)\s(?:[^;]*,)?\s*` + regexp.QuoteMeta(name) + `\s*=`).FindStringIndex(c.code)
		if m == nil {
			return name
		}
		end := m[1]
		for ; end < len(code) && strings.IndexByte(";,\n", c.code[end]) < 0; end++ {
			if strings.IndexByte("([{", c.code[end]) >= 0 {
				if end = c.shuts(end); end < 0 {
					return name
				}
			}
		}
		is := strings.TrimSpace(code[m[1]:end])
		if len(is) > 160 || is == "" || strings.Contains(is, "=>") {
			return name
		}
		if whyPathRe.FindString(is) != is {
			is = "(" + is + ")"
		}
		return is
	}
	for range 2 { // (the one may be made from the other)
		var b strings.Builder
		from := 0
		for _, m := range checkNameRe.FindAllStringIndex(blankScript(wants), -1) {
			b.WriteString(wants[from:m[0]] + stands(wants[m[0]:m[1]]))
			from = m[1]
		}
		wants = b.String() + wants[from:]
	}
	return wants
}

// checkNameRe is a name, with the dot before it where it belongs to something: then it stands for nothing else.
var checkNameRe = regexp.MustCompile(`\.?[A-Za-z_$][\w$]*`)

var whyPathRe = regexp.MustCompile(`[A-Za-z_$][\w$]*(?:(?:\[[^\[\]]*\])*\.[A-Za-z_$][\w$]*)*`)

// whyNames are the names in a condition that may be the page's: score, door.open, crates[0].taken.
func whyNames(code string) (names []string) {
	for _, m := range whyPathRe.FindAllStringIndex(code, -1) {
		if m[0] > 0 && (code[m[0]-1] == '.' || code[m[0]-1] >= '0' && code[m[0]-1] <= '9') {
			continue
		}
		path := code[m[0]:m[1]]
		if strings.HasPrefix(strings.TrimLeft(code[m[1]:], " \t\n"), "(") { // what's called on it
			i := strings.LastIndexByte(path, '.')
			if i < 0 {
				continue
			}
			path = path[:i]
		}
		root, _, deep := strings.Cut(path, ".")
		if !slices.Contains(jsWords, root) && !slices.Contains([]string{"Math", "T", "document", "window"}, root) && !slices.Contains(names, path) || deep && root == "this" && !slices.Contains(names, path) {
			names = append(names, path)
		}
	}
	return names
}

// does is what a function of the page's own does (bodyOf), or gives where it's an arrow without a block; "" when there's none.
func (s script) does(name string) string {
	if body := bodyOf(s.page, name); body != "" {
		return body
	}
	re, err := regexp.Compile(`(?:^|[^\w$.])` + regexp.QuoteMeta(name) + `\s*[=:]\s*(?:async\s*)?(?:\([^()]*\)|[\w$]+)\s*=>\s*`)
	if err != nil {
		return ""
	}
	at := re.FindStringIndex(s.code)
	if at == nil {
		return ""
	}
	end := at[1]
	for ; end < len(s.code) && strings.IndexByte(";,)]}\n", s.code[end]) < 0; end++ {
		if strings.IndexByte("([{", s.code[end]) >= 0 {
			if end = s.shuts(end); end < 0 {
				return ""
			}
		}
	}
	return s.page[at[1]:end]
}

// sets reads the statement that a place stands in, when all it does is set one thing: `gas = Math.max(gas, gas - 1);`.
// Where that begins and ends, and the thing as it's called there; "" for any other.
func (s script) sets(at int) (from, to int, thing string) {
	from = s.begins(at)
	m := setsOneRe.FindStringSubmatchIndex(s.said[from:])
	if m == nil || from+m[1] <= at {
		return 0, 0, ""
	}
	thing = s.said[from+m[2] : from+m[3]]
	if changesRe.MatchString(thing) {
		return 0, 0, ""
	}
	p := s.last(from)
	if p < 0 {
		return 0, 0, ""
	}
	head, _, _ := s.headAt(p)
	word, _ := s.word(p + 1)
	if strings.IndexByte("{};", s.code[p]) < 0 && head == "" && word != "else" && word != "do" && !strings.Contains(s.code[p:from], "\n") {
		return 0, 0, "" // what an arrow gives, one of several in a list, a `case`
	}
	for to = from + m[3]; to < len(s.code); to++ {
		switch c := s.code[to]; {
		case strings.IndexByte("([{", c) >= 0:
			if to = s.shuts(to); to < 0 {
				return 0, 0, ""
			}
		case c == ';':
			return from, to + 1, thing
		case c == '}':
			return from, to, thing
		case strings.IndexByte(",)]", c) >= 0:
			return 0, 0, ""
		case c == '\n':
			if n := s.next(to); n < len(s.code) && s.begins(n+1) == n {
				return from, to, thing
			}
		}
	}
	return 0, 0, ""
}

// setsOneRe is how such a statement begins.
var setsOneRe = regexp.MustCompile(`^(?:(?:\+\+|--)\s*)?([A-Za-z_$][\w$]*(?:\.[A-Za-z_$][\w$]*|\[[^\[\]\n]*\])*)\s*(?:=(?:[^=>]|$)|[-+*/%]=|\+\+|--|[;}\n])`)

// ---------- the page that tells ----------

// changesRe is what changes something, or takes something away by being looked at.
var changesRe = regexp.MustCompile(`(?:^|[^=!<>])=(?:[^=>]|$)|\+\+|--|\b(?:new|delete|await|yield|throw)\b|\brandom\s*\(`)

var (
	readsRe    = regexp.MustCompile(`^(?:includes|has|get|some|every|find|findIndex|filter|map|indexOf|startsWith|endsWith|toLowerCase|toUpperCase|trim|slice|at|join|test|contains|matches|closest|distanceTo|distanceToSquared|length|lengthSq|dot|clone|keys|values|getAttribute|getElementById|querySelector|getBoundingClientRect|now|isNaN|isFinite|isArray|Number|String|Boolean|parseInt|parseFloat|toFixed|charAt)$`)
	callRe     = regexp.MustCompile(`([\w$]+)\s*(\.\s*([\w$]+)\s*)?\(`)
	whyMakesRe = regexp.MustCompile(`\b(?:const|let|var)\s+[\w$]+\s*=|\bfor\s*\(\s*(?:const|let|var)\b[^)]*\)`)
)

// harmless says of a part of a condition that nothing changes when it's looked at once more.
func (s script) harmless(code string, deep int) bool {
	if changesRe.MatchString(code) {
		return false
	}
	for _, m := range callRe.FindAllStringSubmatch(code, -1) {
		owner, name := m[1], m[3]
		if name == "" {
			owner, name = "", m[1]
		}
		if owner == "Math" || readsRe.MatchString(name) || slices.Contains([]string{"if", "while", "for", "return", "switch"}, name) {
			continue
		}
		body := s.does(name)
		if deep == 0 || body == "" || !s.harmless(whyMakesRe.ReplaceAllString(blankScript(body), " "), deep-1) {
			return false
		}
	}
	return true
}

// partsOf takes a condition apart at its && (or, where it has those outside its brackets, its ||).
func (s script) partsOf(g gate) (parts [][2]int, any bool) {
	split := func(op string) (all [][2]int) {
		from := g.from
		for i := g.from; i < g.to; i++ {
			if strings.IndexByte("([{", s.code[i]) >= 0 {
				if i = s.shuts(i); i < 0 {
					return nil
				}
			} else if strings.HasPrefix(s.code[i:], op) {
				all = append(all, [2]int{from, i})
				i += len(op) - 1
				from = i + 1
			}
		}
		return append(all, [2]int{from, g.to})
	}
	if parts = split("||"); len(parts) > 1 {
		return parts, true
	}
	return split("&&"), false
}

var comparesRe = regexp.MustCompile(`^(?:===|!==|==|!=|<=|>=|<|>)`)

// sides are what a part compares: both its sides, or the one thing it asks.
func (s script) sides(from, to int) (all [][2]int, op string) {
	at := -1
	for i := from; i < to; i++ {
		if strings.IndexByte("([{", s.code[i]) >= 0 {
			if i = s.shuts(i); i < 0 {
				return nil, ""
			}
			continue
		}
		if m := comparesRe.FindString(s.code[i:to]); m != "" && !(m == ">" && s.code[i-1] == '=') {
			if at >= 0 || i+len(m) < to && strings.IndexByte("<>", s.code[i+len(m)]) >= 0 {
				return nil, ""
			}
			at, op = i, m
			i += len(m) - 1
		}
	}
	if at >= 0 {
		return [][2]int{{from, at}, {at + len(op), to}}, op
	}
	for from < to && strings.IndexByte("! \t\r\n", s.code[from]) >= 0 {
		from++
	}
	return [][2]int{{from, to}}, ""
}

// telling is the page with those places telling what they saw: each condition hands on what came of it, and each line that
// stands among others has a word before it. at says which number a place has.
func (s script) telling(ways []way) (page string, at map[int]int) {
	type edit struct {
		from, to int
		is       string
	}
	var edits []edit
	at = map[int]int{}
	put := func(from, to int, is func(k int) string) {
		if _, had := at[from]; had || len(at) >= whyPlaces || slices.ContainsFunc(edits, func(e edit) bool { return from < e.to && to > e.from }) {
			return
		}
		at[from] = len(at)
		edits = append(edits, edit{from, to, is(at[from])})
	}
	whole := func(from, to int) string { // a // in it would take what comes behind it along
		return s.page[from:to] + map[bool]string{true: "\n"}[strings.Contains(s.page[from:to], "//")]
	}
	var all func(w way)
	all = func(w way) {
		if w.end > 0 { // what it sets, before that and after it
			put(w.stmt, w.end, func(k int) string {
				return fmt.Sprintf("{globalThis.__chimeraSet(%d,()=>(%s));%s;globalThis.__chimeraSet(%[1]d,()=>(%[2]s),1);}", k, w.thing, whole(w.stmt, w.end))
			})
		} else if w.alone {
			put(w.stmt, w.stmt, func(k int) string { return fmt.Sprintf(";globalThis.__chimeraSee(%d,false,[],1);", k) })
		}
		for _, g := range w.gates {
			parts, any := s.partsOf(g)
			var b strings.Builder
			for i, p := range parts {
				if i > 0 {
					b.WriteByte(',')
				}
				if !s.harmless(s.code[p[0]:p[1]], 2) {
					b.WriteString("[null]")
					continue
				}
				b.WriteString("[()=>(" + s.said[p[0]:p[1]] + ")")
				sides, _ := s.sides(p[0], p[1])
				for _, x := range sides {
					b.WriteString(",()=>(" + s.said[x[0]:x[1]] + ")")
				}
				b.WriteByte(']')
			}
			put(g.from, g.to, func(k int) string {
				return fmt.Sprintf("globalThis.__chimeraSee(%d,%t,[%s],(%s))", k, any, b.String(), whole(g.from, g.to))
			})
		}
		for _, c := range w.calls {
			all(c)
		}
	}
	for _, w := range ways {
		all(w)
	}
	var made func(w way)
	made = func(w way) {
		for _, g := range w.gates {
			for _, some := range g.made {
				for _, m := range some {
					all(m)
				}
			}
		}
		for _, c := range w.calls {
			made(c)
		}
	}
	for _, w := range ways {
		made(w)
	}
	slices.SortFunc(edits, func(a, b edit) int { return b.from - a.from })
	page = s.page
	for _, e := range edits {
		page = page[:e.from] + e.is + page[e.to:]
	}
	return page, at
}

// twinSeeJS keeps what those places say: how often each was come to and held while a check ran, and how often it had held
// before that, on a page nobody had touched yet.
const twinSeeJS = `{ let all = [], begun = false;
const say = (v) => (typeof v === "number" ? String(Number(v.toPrecision(5))) : typeof v === "string" ? JSON.stringify(v.slice(0, 40)) : v === null || (typeof v !== "object" && typeof v !== "function") ? String(v) : Array.isArray(v) ? v.length + " items" : "");
const ask = (f) => { try { return f(); } catch (e) { return null; } };
globalThis.__chimeraSee = (k, any, parts, v) => {
  const s = all[k] || (all[k] = { n: 0, held: 0, before: 0, yes: parts.map(() => 0), best: -1, as: [], first: null, all: 0 });
  if (begun) { s.n++; if (v) s.held++; } else if (v) s.before++;
  if (++s.all > 50000 || (!begun && (!v || s.first))) return v;
  const is = parts.map(([f]) => (f ? ask(() => String(!!f())) : null)), yes = is.filter((x) => x === "true").length;
  const told = () => is.map((x, i) => [x || "", ...parts[i].slice(1).map((f) => ask(() => say(f())) || "")]);
  if (v && !s.first) s.first = told();
  if (!begun) return v;
  is.forEach((x, i) => { if (x === "true") s.yes[i]++; });
  if (yes >= s.best) { s.best = yes; s.as = told(); }
  return v;
};
// What a line sets, before it and after it: whether it changed anything, from what to what, and for the first changes
// which lines had called it.
globalThis.__chimeraSet = (k, f, done) => {
  const s = all[k] || (all[k] = { n: 0, held: 0, before: 0, yes: [], best: -1, as: [], first: null, all: 0, sets: 0, moved: 0, steps: [] }), is = ask(f);
  if (!done) { s.was = is; if (begun) s.n++; else s.before++; return; }
  if (!begun || ++s.sets > 50000) return;
  if (Object.is(is, s.was)) { s.stays = say(is); return; }
  if (!s.moved++) s.from = say(s.was);
  s.to = say(is);
  if (s.steps.length < 3) s.steps.push([say(s.was), say(is), ...String(new Error().stack).split("\n").slice(2, 9).map((l) => (!l.includes("<anonymous>") && /:(\d+):\d+\)?$/.exec(l) || [])[1] || "")]);
};
globalThis.__chimeraSeen = (go) => { if (go) begun = true; return all; };
}`

// placeSaw is what one of them saw.
type placeSaw struct {
	N      int        `json:"n"`
	Held   int        `json:"held"`
	Before int        `json:"before"`
	Yes    []int      `json:"yes"`
	As     [][]string `json:"as"`    // what its parts gave when it was nearest to holding,
	First  [][]string `json:"first"` // and the first time it held
	// Of a line that sets one thing: how often it did so and how often that changed it, what it left it as when it didn't,
	// from what to what it went in all, and the first three changes, each with the lines that had called it.
	Sets  int        `json:"sets"`
	Moved int        `json:"moved"`
	Stays string     `json:"stays"`
	From  string     `json:"from"`
	To    string     `json:"to"`
	Steps [][]string `json:"steps"`
}

// ---------- in words ----------

// times are how often, in words.
func times(n int) string {
	switch n {
	case 1:
		return "once"
	case 2:
		return "twice"
	}
	return fmt.Sprintf("%d times", n)
}

func (s script) lineOf(at int) int { return strings.Count(s.page[:at], "\n") + 1 }

// quoted is the line of the page a place stands on, short enough.
func (s script) quoted(at int) string {
	from := strings.LastIndexByte(s.page[:at], '\n') + 1
	line, _, _ := strings.Cut(s.page[from:], "\n")
	return inlineCode(clipLine(line, at-from+1))
}

// whySaw is what all the places saw, each found by where it stands.
type whySaw struct {
	script
	saw []*placeSaw
	at  map[int]int
}

func (s whySaw) of(from int) placeSaw {
	if k, had := s.at[from]; had && k < len(s.saw) && s.saw[k] != nil {
		return *s.saw[k]
	}
	return placeSaw{}
}

// partWords say what the parts of a condition gave (as), those first that weren't so. always: which of them never were.
func (s whySaw) partWords(g gate, as [][]string, always func(i int) bool) string {
	parts, _ := s.partsOf(g)
	var no, yes []string
	for i, p := range parts {
		if i >= len(as) || len(as[i]) == 0 {
			break
		}
		is := as[i]
		w := inlineCode(strings.Join(strings.Fields(s.said[p[0]:p[1]]), " "))
		if is[0] == "" {
			no = append(no, w+" not looked at")
			continue
		}
		w += " " + is[0]
		sides, op := s.sides(p[0], p[1])
		if op != "" && len(is) == 3 && is[1] != "" && is[2] != "" {
			w += " (" + is[1] + " " + op + " " + is[2] + ")"
		} else if op == "" && len(is) == 2 && is[1] != "" && is[1] != "true" && is[1] != "false" {
			w += " (" + inlineCode(strings.TrimSpace(s.said[sides[0][0]:sides[0][1]])) + " is " + is[1] + ")"
		}
		if is[0] == "false" {
			if always(i) {
				w += ", as every time"
			}
			no = append(no, w)
		} else {
			yes = append(yes, w)
		}
	}
	all := append(no, yes...)
	if len(all) > whyParts {
		all = all[:whyParts]
	}
	return strings.Join(all, "; ")
}

// gateWords say how it went at a condition when it was nearest to holding, and what had made it so.
func (s whySaw) gateWords(g gate, v placeSaw) string {
	parts, any := s.partsOf(g)
	w := s.partWords(g, v.As, func(i int) bool { return i < len(v.Yes) && v.Yes[i] == 0 && v.N > 1 && !any })
	stands := map[bool]string{true: "true", false: "false"}[g.turns]
	for i, some := range g.made {
		if i >= len(v.As) || len(v.As[i]) == 0 || v.As[i][0] != stands {
			continue
		}
		for _, m := range some {
			if how, when := s.ranWords(m); how != "" {
				w += fmt.Sprintf(". What made %s %s: line %d, %s. It ran %s%s", inlineCode(strings.TrimSpace(s.said[parts[i][0]:parts[i][1]])), stands, s.lineOf(m.at), s.quoted(m.at), how, when)
				break
			}
		}
	}
	return w
}

// ranWords say how often the page came to a way's place ("": never) and how things stood the first time.
func (s whySaw) ranWords(w way) (how, when string) {
	before, then, when := s.ran(w)
	switch how = times(before + then); {
	case before+then == 0:
		return "", ""
	case then == 0:
		how += " before the check began, by the page itself"
	case before > 0:
		how += ", " + times(before) + " of that before the check began, by the page itself"
	}
	if when != "" {
		when = "; the first time: " + when
	}
	return how, when
}

// ran is how often the page came to a way's place, before the check began and then, and what stood on that way the first
// time.
func (s whySaw) ran(w way) (before, then int, when string) {
	if v := s.of(w.stmt); w.alone {
		before, then = v.Before, v.N
	} else if len(w.gates) > 0 && !w.gates[0].turns {
		v = s.of(w.gates[0].from)
		before, then = v.Before, v.Held
	}
	if before+then == 0 {
		return 0, 0, ""
	}
	for _, g := range w.gates {
		if v := s.of(g.from); !g.turns && len(v.First) > 0 {
			return before, then, s.partWords(g, v.First, func(int) bool { return false })
		}
	}
	for _, c := range w.calls {
		if b, t, on := s.ran(c); b+t > 0 {
			return before, then, on
		}
	}
	return before, then, ""
}

// went says how a way went: ran, how often its place was come to; else what kept it from that ("": nobody can say).
func (s whySaw) went(w way) (ran int, why string) {
	if v := s.of(w.stmt); w.alone && v.N > 0 {
		return v.N, ""
	}
	for i, g := range w.gates {
		v := s.of(g.from)
		if v.N == 0 {
			continue
		}
		here := s.lineOf(g.from)
		switch {
		case g.turns && v.Held == 0: // on to what's nearer, and that wasn't come to
			return 0, ""
		case g.turns:
			return 0, fmt.Sprintf("Line %d, %s, led away from there %s of %d. The last time: %s", here, s.quoted(g.from), times(v.Held), v.N, s.gateWords(g, v))
		case v.Held > 0:
			if i == 0 && !w.alone {
				return v.Held, ""
			}
			return 0, ""
		}
		which := "Its condition"
		if here != s.lineOf(w.at) {
			which = fmt.Sprintf("It stands under line %d, %s, and that condition", here, s.quoted(g.from))
		}
		return 0, fmt.Sprintf("%s was looked at %s and was never true. The closest it came: %s", which, times(v.N), s.gateWords(g, v))
	}
	if w.fn == "" {
		return 0, ""
	}
	if len(w.calls) == 0 {
		if refs := regexp.MustCompile(`(?:^|[^\w$])`+regexp.QuoteMeta(w.fn)+`(?:[^\w$]|$)`).FindAllString(s.page, 3); len(refs) == 1 {
			return 0, "It's in " + inlineCode(w.fn) + ", and nothing on the page calls that"
		}
		return 0, ""
	}
	for _, c := range w.calls {
		n, more := s.went(c)
		if n > 0 {
			return 0, ""
		}
		if more != "" && why == "" {
			why = fmt.Sprintf("It's in %s, which line %d calls: %s. %s", inlineCode(w.fn), s.lineOf(c.at), s.quoted(c.at), more)
		}
	}
	return 0, why
}

// did says what a line that ran did to the thing it sets, and whether that was nothing. In a game the gas never got less:
// `gas = Math.max(gas, gas - 11 * dt);` ran with every picture while the flame burned. In another a block could never be
// built: one line put it there and the next took it away again. Both had been read and called right (Dec 26 2026).
func (s whySaw) did(w way) (is string, nothing bool) {
	v, thing := s.of(w.stmt), inlineCode(w.thing)
	switch {
	case w.end == 0 || v.Sets == 0:
		return ".", false
	case v.Moved == 0:
		if v.Stays != "" {
			is = ", " + v.Stays
		}
		return " and changed nothing: " + thing + " was the same after it as before it, every time" + is + ".", true
	case v.Moved > len(v.Steps):
		if v.From == "" || v.To == "" {
			return ".", false
		}
		return ": by it " + thing + " went from " + v.From + " to " + v.To + ".", false
	}
	// Each change, with the line it came from: where there are several, the one that's another for each of them.
	from := make([][]string, len(v.Steps))
	for i, step := range v.Steps {
		if len(step) > 3 {
			from[i] = slices.DeleteFunc(slices.Clone(step[3:]), func(l string) bool { return l == "" })
		}
	}
	theirOwn(from)
	called := false
	var all []string
	for i, step := range v.Steps {
		if step[0] == "" || step[1] == "" {
			return ".", false
		}
		one := "from " + step[0] + " to " + step[1]
		if f := from[i]; len(f) > 0 {
			by := f[len(f)-1]
			if len(from) == 1 {
				by = f[0]
			}
			if n, err := strconv.Atoi(by); err == nil && n != s.lineOf(w.at) {
				one += ", called by line " + by + s.lineAt(n)
				called = true
			}
		}
		all = append(all, one)
	}
	if !called && v.From != v.To {
		all = []string{"from " + v.From + " to " + v.To}
	}
	return ": by it " + thing + " went " + strings.Join(all, "; then ") + ".", false
}

// theirOwn takes the outer callers away that all of them have in common.
func theirOwn(from [][]string) {
	for len(from) > 1 {
		for _, f := range from {
			if len(f) == 0 || len(from[0]) == 0 || f[len(f)-1] != from[0][len(from[0])-1] {
				return
			}
		}
		for i, f := range from {
			from[i] = f[:len(f)-1]
		}
	}
}

// lineAt is a line of the page by its number, as it's quoted.
func (s script) lineAt(n int) string {
	for l := range strings.SplitSeq(s.page, "\n") {
		if n--; n == 0 {
			return " " + inlineCode(clipLine(strings.TrimSpace(l), 1))
		}
	}
	return ""
}

// words are what those places saw, the ones first where something stood in the way.
func (s whySaw) words(ways []way) string {
	var in, ran []string
	told := map[string]bool{}
	for _, w := range ways {
		line := fmt.Sprintf("line %d, %s", s.lineOf(w.at), s.quoted(w.at))
		if w.against {
			if how, when := s.ranWords(w); how != "" && !told[line] {
				told[line] = true
				in = append(in, capFirst(line)+", set it otherwise. It ran "+how+sentence(when))
			}
			continue
		}
		n, why := s.went(w)
		switch {
		case why != "" && !told[why]:
			told[why] = true
			never := ", never ran. "
			if before, _, _ := s.ran(w); before > 0 {
				never = ", ran " + times(before) + " before the check began, by the page itself, and never since. "
			}
			in = append(in, capFirst(line)+never+sentence(why))
		case why == "" && n > 0 && !told[line]:
			told[line] = true
			if did, nothing := s.did(w); nothing {
				in = append(in, capFirst(line)+", ran "+times(n)+did)
			} else {
				ran = append(ran, capFirst(line)+", ran "+times(n)+did)
			}
		}
	}
	out := ""
	for i, l := range append(in, ran...) {
		if i >= whyWays || len(out)+len(l) > whyTells {
			break
		}
		out += "\n- " + l
	}
	return out
}

// inWaySaid is how what stood in the way of a check is told, to whoever is asked about it.
func inWaySaid(c twinCheck) string {
	if c.InWay == "" {
		return ""
	}
	return "\nThe lines of the page that would have made it so, as Chimera saw them while the check ran once more:" + c.InWay
}

// waysOf are the ways to the lines that would have made a condition of a check's come true, with those to the lines that
// speak against that: `!st.missed` was never so, since line 352 had set it before the train moved.
func (s script) waysOf(wants string) (ways []way) {
	for _, at := range s.whySets(wants, 1) {
		if ways = append(ways, s.wayTo(at, whyDeep)); len(ways) == 2*whyWays {
			break
		}
	}
	if some := slices.DeleteFunc(slices.Clone(ways), func(w way) bool { return beginsRe.MatchString(w.fn) }); len(some) > 0 {
		ways = some
	}
	for i := range ways {
		if ways[i].stmt, ways[i].end, ways[i].thing = s.sets(ways[i].at); ways[i].end == 0 {
			ways[i].stmt = s.begins(ways[i].at)
		}
		ways[i].alone = ways[i].alone || ways[i].end > 0
		s.whoMade(&ways[i])
	}
	// And those that set it otherwise: "it's still going on", and it had been over before the check began.
	own := strings.TrimSpace(arrowRe.ReplaceAllString(wants, ""))
	if c := (script{own, blankScript(own), own}); strings.HasPrefix(own, "(") && c.shuts(0) == len(own)-1 {
		own = own[1 : len(own)-1]
	}
	c := script{own, blankScript(own), own}
	parts, _ := c.partsOf(gate{to: len(own)})
	for _, p := range parts {
		for _, w := range s.speaking(contrary(own[p[0]:p[1]])) {
			w.against = true
			ways = append(ways, w)
		}
	}
	return ways
}

var arrowRe = regexp.MustCompile(`^\s*(?:async\s*)?(?:\([^()]*\)|[\w$]+)\s*=>\s*`)

// contrary is what has to be so for a part of a condition not to hold: of `!st.missed` that's `st.missed`. "" when it
// speaks of more than one thing.
func contrary(part string) string {
	m := flagRe.FindStringSubmatch(strings.TrimSpace(part))
	switch {
	case m == nil:
		return ""
	case strings.HasPrefix(m[3], "!"):
		return m[2] + " === " + m[4]
	case m[3] != "":
		return m[2] + " !== " + m[4]
	case m[1] == "!":
		return m[2]
	}
	return "!" + m[2]
}

// speaking are the ways to the lines that make just that so, but for those that begin everything anew.
func (s script) speaking(is string) (ways []way) {
	if is == "" {
		return nil
	}
	for _, at := range s.whySets(is, 3) {
		if w := s.wayTo(at, 1); !beginsRe.MatchString(w.fn) {
			ways = append(ways, w)
		}
	}
	return ways
}

// whoMade finds for each condition on a way the lines that make it stand there.
func (s script) whoMade(w *way) {
	for i, g := range w.gates {
		parts, _ := s.partsOf(g)
		made := make([][]way, len(parts))
		for k, p := range parts {
			is := strings.TrimSpace(s.said[p[0]:p[1]])
			if !g.turns {
				is = contrary(is)
			} else if !flagRe.MatchString(is) {
				is = ""
			}
			made[k] = s.speaking(is)
		}
		w.gates[i].made = made
	}
	for i := range w.calls {
		s.whoMade(&w.calls[i])
	}
}

var (
	// flagRe is a part of a condition that speaks of one thing alone: !st.missed, state !== "playing".
	flagRe = regexp.MustCompile("^(!?)\\s*([A-Za-z_$][\\w$.\\[\\]]*)\\s*(?:(===?|!==?)\\s*(\"[^\"]*\"|'[^']*'|true|false))?$")
	// beginsRe are the functions that set everything to how it begins: that they ran says nothing.
	beginsRe = regexp.MustCompile(`(?i)^(?:constructor|start|restart|reset|begin|init|setup|new|play|launch)`)
)

// assertsIn are the conditions a check goes by, all of them: for one that said which it was no other way.
func assertsIn(code string) string {
	var all []string
	blank := blankScript(code)
	for _, m := range assertRe.FindAllStringIndex(blank, -1) {
		end := (script{code: blank}).shuts(m[1] - 1)
		if end < 0 {
			end = len(code)
		}
		all = append(all, code[m[1]:end])
	}
	return strings.Join(all, ";\n")
}

var assertRe = regexp.MustCompile(`\bT\.(?:assert|until|soon)\(`)
