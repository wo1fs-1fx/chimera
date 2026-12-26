package main

// diagram_text.go: what a model wrote in a ```d2 block, read forgivingly and written out again so that D2 takes it
// (diagram.go draws it).
//
// D2 stops at the first slip, and small models make the same few: a label with a brace or a quote in it, a shape there
// isn't (database), a box named by one of D2's own words (steps, link), a bracket that's never closed. So the text is
// read here into boxes, arrows and settings, and only what's known is written out, every name and label in quotes.
// Nothing else gets through: no files or web addresses to bring in (imports, icons, links), and no colours, since a pale
// fill under Chimera's light words can't be read.

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// dgStmt is one statement: a box (one name), an arrow (two names or more) or, with neither, nothing.
type dgStmt struct {
	ids   [][]string // each a path: a group's box is group, box
	ops   []string   // between them: "->", "<-", "<->" or "--"
	label string
	head  string   // a shape only the end of an arrow has
	sets  []dgSet  // what's set on it: its shape, a dashed line
	kids  []dgStmt // what's in its braces
}

type dgSet struct{ key, value string }

func (s *dgStmt) set(key, value string) {
	for i := range s.sets {
		if s.sets[i].key == key {
			s.sets[i].value = value
			return
		}
	}
	s.sets = append(s.sets, dgSet{key, value})
}

func (s dgStmt) get(key string) string {
	for _, x := range s.sets {
		if x.key == key {
			return x.value
		}
	}
	return ""
}

// ---------- reading ----------

type dgReader struct {
	s    string
	i    int
	open bool // more braces open than close: a group then ends where its lines go back out
	used map[string]bool
}

// readDiagram reads a diagram's text. What it can't make anything of is left out.
func readDiagram(src string) dgStmt {
	src = strings.ReplaceAll(strings.ReplaceAll(src, "\r\n", "\n"), "\t", "  ")
	r := &dgReader{s: src, used: map[string]bool{}}
	r.open = strings.Count(src, "{") > strings.Count(src, "}")
	for _, l := range strings.Split(src, "\n") { // names that arrows go to or from are boxes, whatever they're called
		if head, _, _ := cutOutside(l, ":"); dgArrow.MatchString(head) {
			names, _ := dgEnds(head)
			for _, p := range names {
				r.used[strings.ToLower(p[len(p)-1])] = true
			}
		}
	}
	root := dgStmt{}
	r.block(&root, -1)
	root.pointed()
	return root
}

// block reads statements into the box they're in until its bracket closes. in is how far in the line that opened it
// begins (-1: the whole text).
func (r *dgReader) block(box *dgStmt, in int) {
	for {
		for r.i < len(r.s) && strings.ContainsRune(" \n;,", rune(r.s[r.i])) {
			r.i++
		}
		if r.i >= len(r.s) {
			return
		}
		c := r.s[r.i]
		switch {
		case c == '}':
			r.i++
			if in < 0 {
				continue // one too many
			}
			return
		case c == '#':
			r.skipLine()
			continue
		}
		if r.open && in >= 0 && r.begins() && r.indent() <= in {
			return // its bracket was forgotten
		}
		at := r.i
		r.statement(box, in < 0)
		if r.i == at {
			r.i++ // never stand still
		}
	}
}

// indent is how far in the line at i begins, and begins whether i is where it does.
func (r *dgReader) indent() int {
	line := r.s[strings.LastIndexByte(r.s[:r.i], '\n')+1:]
	return len(line) - len(strings.TrimLeft(line, " "))
}

func (r *dgReader) begins() bool {
	return strings.TrimSpace(r.s[strings.LastIndexByte(r.s[:r.i], '\n')+1:r.i]) == ""
}

func (r *dgReader) skipLine() {
	if n := strings.IndexByte(r.s[r.i:], '\n'); n >= 0 {
		r.i += n
	} else {
		r.i = len(r.s)
	}
}

func (r *dgReader) statement(box *dgStmt, root bool) {
	in := r.indent()
	head := r.head()
	st := dgStmt{}
	known := !strings.ContainsAny(strings.TrimSpace(head), "*&$@(") && strings.TrimSpace(head) != "" // globs, filters, variables, imports, one of several arrows
	if known {
		st.ids, st.ops = dgEnds(head)
		known = len(st.ids) > 0
	}
	hasMap := false
	if r.i < len(r.s) && r.s[r.i] == ':' {
		r.i++
		st.label, hasMap = r.value(!root)
	} else if r.i < len(r.s) && r.s[r.i] == '{' {
		hasMap = true
	}
	inside, from := dgStmt{}, r.i
	if hasMap {
		r.i++ // its bracket
		r.block(&inside, in)
	}
	if !known {
		return
	}
	if len(st.ids) == 1 && r.setting(box, st, inside, root) {
		return
	}
	if len(st.ids) > 1 && len(inside.kids) > 0 { // nothing can stand in an arrow: they're words, {"items": 3}
		if words := r.s[from:r.i]; !strings.Contains(words, "\n") {
			st.label = strings.TrimSpace(st.label + " " + words)
		}
		inside = dgStmt{}
	}
	st.sets, st.kids = inside.sets, inside.kids
	if inside.label != "" {
		st.label = inside.label
	}
	box.kids = append(box.kids, st)
}

// head reads a statement up to its colon, its bracket or its end.
func (r *dgReader) head() string {
	from := r.i
	for r.i < len(r.s) {
		switch c := r.s[r.i]; c {
		case ':', '{', '}', ';', '\n':
			return r.s[from:r.i]
		case '"', '\'':
			r.i += dgClosing(r.s[r.i+1:], c) + 1
		}
		r.i++
	}
	return r.s[from:r.i]
}

// dgClosing is where in its line the quote is closed (-1: it isn't). One after a backslash is among the words.
func dgClosing(s string, quote byte) int {
	for i := 0; i < len(s) && s[i] != '\n'; i++ {
		if s[i] == quote {
			return i
		}
		if s[i] == '\\' {
			i++
		}
	}
	return -1
}

var (
	dgSettings = regexp.MustCompile(`^\s*(?:"?[\w-]+"?\.)*[\w-]+\s*:`) // what the inside of a box's brackets begins with
	dgBlockEnd = regexp.MustCompile("^(\\|+`?)([a-z]*)")
)

// value reads what's after a colon: a label, and whether a bracket opens after it (r.i is then at the bracket).
func (r *dgReader) value(nested bool) (label string, opens bool) {
	for r.i < len(r.s) && r.s[r.i] == ' ' {
		r.i++
	}
	if r.i >= len(r.s) {
		return "", false
	}
	switch c := r.s[r.i]; c {
	case '\n', ';':
		return "", false
	case '{':
		return "", true
	case '|':
		m := dgBlockEnd.FindStringSubmatch(r.s[r.i:])
		ends := strings.Repeat("|", strings.Count(m[1], "|"))
		if strings.HasSuffix(m[1], "`") {
			ends = "`" + ends
		}
		from := r.i + len(m[0])
		n := strings.Index(r.s[from:], ends)
		if n < 0 {
			n = len(r.s) - from
		}
		label = dgPlainLines(r.s[from : from+n])
		r.i = min(len(r.s), from+n+len(ends))
	case '"', '\'':
		line := r.s[r.i+1:]
		if n := strings.IndexByte(line, '\n'); n >= 0 {
			line = line[:n]
		}
		end := len(line) // no closing quote: the rest of the line
		for j := 0; j < len(line); j++ {
			if line[j] == '\\' {
				j++
				continue
			}
			if line[j] != c {
				continue
			}
			after := strings.TrimLeft(line[j+1:], " ")
			if after == "" || strings.ContainsRune("{;}#", rune(after[0])) { // else a quote among the words
				end = j
				break
			}
		}
		label = line[:end]
		r.i = min(len(r.s), r.i+1+end+1)
		if end == len(line) {
			r.i = min(len(r.s), r.i-1)
		}
		label = strings.NewReplacer(`\\`, `\`, `\"`, `"`, `\'`, `'`, `\n`, "\n", `\$`, `$`).Replace(label)
	default:
		from := r.i
	words:
		for r.i < len(r.s) {
			switch r.s[r.i] {
			case '\n', ';':
				break words
			case '#':
				if r.i > from && r.s[r.i-1] == ' ' && r.i+1 < len(r.s) && r.s[r.i+1] == ' ' {
					break words
				}
			case '}':
				if nested {
					break words
				}
			case '{':
				line := r.s[r.i+1:]
				if n := strings.IndexByte(line, '\n'); n >= 0 {
					line = line[:n]
				}
				rest := strings.TrimSpace(line)
				if rest == "" || strings.HasPrefix(rest, "#") || dgSettings.MatchString(line) {
					break words
				}
				if n := strings.IndexByte(line, '}'); n >= 0 {
					r.i += n + 1 // braces among the words
				}
			}
			r.i++
		}
		label = strings.ReplaceAll(strings.TrimSpace(r.s[from:r.i]), `\n`, "\n")
	}
	for r.i < len(r.s) && r.s[r.i] == ' ' {
		r.i++
	}
	return strings.TrimSpace(label), r.i < len(r.s) && r.s[r.i] == '{'
}

// dgPlainLines is Markdown as the words of a label.
func dgPlainLines(s string) string {
	var out []string
	for _, l := range strings.Split(s, "\n") {
		l = strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(l), "#"))
		if rest, ok := strings.CutPrefix(l, "- "); ok {
			l = "• " + rest
		}
		if l = strings.NewReplacer("**", "", "__", "", "`", "").Replace(l); l != "" {
			out = append(out, l)
		}
	}
	return strings.Join(out, "\n")
}

// dgArrow is an arrow as models write it: D2's own four, and Mermaid's and typed ones.
var dgArrow = regexp.MustCompile(`<[-=—–]+>+|[-=—–]+>+|<[-=—–]+|--+|[→⇒⟶]|[←⇐]|[↔⇔]`)

// dgEnds takes a statement's head apart: the names in it, and the arrows between them.
func dgEnds(head string) (ids [][]string, ops []string) {
	masked := maskQuoted(head)
	from := 0
	add := func(s string) bool {
		p := dgPath(s)
		if p != nil {
			ids = append(ids, p)
		}
		return p != nil
	}
	for _, m := range dgArrow.FindAllStringIndex(masked, -1) {
		if !add(head[from:m[0]]) {
			return nil, nil
		}
		op := masked[m[0]:m[1]]
		left, right := strings.ContainsAny(op, "<←⇐↔⇔"), strings.ContainsAny(op, ">→⇒⟶↔⇔")
		ops = append(ops, map[[2]bool]string{{true, true}: "<->", {true, false}: "<-", {false, true}: "->"}[[2]bool{left, right}])
		if ops[len(ops)-1] == "" {
			ops[len(ops)-1] = "--"
		}
		from = m[1]
	}
	if !add(head[from:]) {
		return nil, nil
	}
	return ids, ops
}

// dgPath is a name with the groups it's in: group.box, "a name with. dots".box
func dgPath(s string) []string {
	masked, from := maskQuoted(s), 0
	var out []string
	for i := 0; i <= len(s); i++ {
		if i < len(s) && masked[i] != '.' {
			continue
		}
		p := strings.TrimSpace(s[from:i])
		if len(p) >= 2 && (p[0] == '"' || p[0] == '\'') && p[len(p)-1] == p[0] {
			p = p[1 : len(p)-1]
		}
		if p = strings.Join(strings.Fields(dgPlain.Replace(p)), " "); p != "" {
			out = append(out, p)
		}
		from = i + 1
	}
	return out
}

// dgPlain takes the backslashes out of a name.
var dgPlain = strings.NewReplacer(`\\`, `\`, `\"`, `"`, `\'`, `'`, `\$`, `$`, `\n`, " ")

// maskQuoted is s with what's in quotes blanked out, byte for byte as long.
func maskQuoted(s string) string {
	b, q := []byte(s), byte(0)
	for i := 0; i < len(b); i++ {
		c := b[i]
		switch {
		case q != 0 && c == '\\' && i+1 < len(b): // the letter after it is no quote
			b[i], b[i+1] = ' ', ' '
			i++
		case q == 0 && (c == '"' || c == '\'' && dgClosing(s[i+1:], c) >= 0):
			q = c
		case q != 0 && c == q:
			q = 0
		case q != 0:
			b[i] = ' '
		}
	}
	return string(b)
}

func cutOutside(s, sep string) (before, after string, ok bool) {
	if i := strings.Index(maskQuoted(s), sep); i >= 0 {
		return s[:i], s[i+len(sep):], true
	}
	return s, "", false
}

// ---------- D2's own words ----------

// dgWords are the names D2 keeps for itself. As a box's name they go in quotes.
var dgWords = []string{"label", "shape", "icon", "link", "tooltip", "class", "style", "near", "width", "height", "top", "left", "direction",
	"constraint", "grid-rows", "grid-columns", "grid-gap", "vertical-gap", "horizontal-gap", "source-arrowhead", "target-arrowhead",
	"vars", "classes", "layers", "scenarios", "steps", "filled", "suspend", "unsuspend", "layout"}

// dgShapes are the shapes there are, and what's meant by others models write.
var dgShapes = map[string]string{
	"rectangle": "", "square": "", "page": "", "parallelogram": "", "document": "", "cylinder": "", "queue": "", "package": "", "step": "",
	"callout": "", "stored_data": "", "person": "", "diamond": "", "oval": "", "circle": "", "hexagon": "", "cloud": "", "text": "", "class": "",
	"sql_table": "", "sequence_diagram": "",
	"database": "cylinder", "db": "cylinder", "storage": "cylinder", "disk": "cylinder", "ellipse": "oval", "pill": "oval", "stadium": "oval",
	"rhombus": "diamond", "decision": "diamond", "actor": "person", "user": "person", "c4-person": "person", "file": "page", "note": "page",
	"folder": "package", "hex": "hexagon", "bubble": "callout", "sequence": "sequence_diagram", "sequence-diagram": "sequence_diagram", "sequencediagram": "sequence_diagram",
}

func dgShape(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	if to, ok := dgShapes[s]; ok {
		return firstOf(to, s)
	}
	return ""
}

var (
	dgNear  = []string{"top-left", "top-center", "top-right", "center-left", "center-right", "bottom-left", "bottom-center", "bottom-right"}
	dgHeads = []string{"triangle", "arrow", "diamond", "circle", "box", "cf-one", "cf-one-required", "cf-many", "cf-many-required", "cross"}
	dgKeys  = []string{"primary_key", "foreign_key", "unique"}
)

func isDgWord(s string) bool { return slices.Contains(dgWords, strings.ToLower(s)) }

// setting takes a statement that sets something: on the box it stands in (shape: cylinder) or on one it names
// (db.shape: cylinder). It says whether it was one, also when nothing is made of it (a colour).
func (r *dgReader) setting(box *dgStmt, st, inside dgStmt, root bool) bool {
	p := st.ids[0]
	at := slices.IndexFunc(p, isDgWord)
	if at < 0 {
		return false
	}
	word := strings.ToLower(p[at])
	if at == 0 && r.used[word] && len(p) == 1 {
		return false // an arrow goes to it: it's a box of that name
	}
	if root && at == 0 && len(p) == 1 {
		switch word {
		case "direction", "vars", "classes", "style", "shape", "grid-rows", "grid-columns", "grid-gap", "vertical-gap", "horizontal-gap":
		case "layers", "scenarios", "steps":
			if st.label == "" && len(inside.kids) > 0 && !slices.ContainsFunc(inside.kids, func(k dgStmt) bool { return len(k.kids) == 0 }) {
				return true // drawings of their own, one after another: not in a chat's one picture
			}
			return false
		default:
			return false // the whole drawing has no label, link or icon: a box of that name
		}
	}
	to := box
	if at > 0 { // on a box it names: said again with only that
		box.kids = append(box.kids, dgStmt{ids: [][]string{p[:at]}})
		to = &box.kids[len(box.kids)-1]
	}
	key, value := strings.ToLower(strings.Join(p[at:], ".")), strings.TrimSpace(st.label)
	oneOf := func(all []string) {
		if v := strings.ToLower(value); slices.Contains(all, v) {
			to.set(key, v)
		}
	}
	number := func(low, high int) {
		if n, err := strconv.Atoi(value); err == nil && n >= low && n <= high {
			to.set(key, strconv.Itoa(n))
		}
	}
	switch {
	case key == "label":
		to.label = value
	case key == "shape":
		if s := dgShape(value); s != "" {
			to.set("shape", s)
		} else if v := strings.ToLower(value); slices.Contains(dgHeads, v) {
			to.head = v // of an arrow's end, whose braces these are
		}
	case key == "near":
		oneOf(dgNear)
	case key == "constraint":
		oneOf(dgKeys)
	case strings.HasPrefix(key, "grid-") || strings.HasSuffix(key, "-gap"):
		number(0, 200)
	case key == "style.stroke-dash":
		number(0, 10)
	case key == "style.border-radius":
		number(0, 20)
	case key == "style.bold", key == "style.italic", key == "style.multiple":
		oneOf([]string{"true", "false"})
	case key == "style": // a block of them
		for _, k := range inside.kids {
			if len(k.ids) == 1 {
				r.setting(to, dgStmt{ids: [][]string{append([]string{"style"}, k.ids[0]...)}, label: k.label}, dgStmt{}, false)
			}
		}
	case strings.HasPrefix(key, "source-arrowhead") || strings.HasPrefix(key, "target-arrowhead"):
		end, what, _ := strings.Cut(key, ".")
		shape := firstOf(inside.head, inside.get("shape"))
		if what == "shape" {
			shape = strings.ToLower(value)
		} else if v := firstOf(value, inside.label); v != "" && (what == "" || what == "label") {
			to.set(end+".label", v)
		}
		if slices.Contains(dgHeads, shape) {
			to.set(end+".shape", shape)
		}
	}
	return true
}

// pointed has every arrow go to the box that's meant. To D2 a box in a group goes by its group's name too (main.c2), and by
// its own alone only for the arrows that stand in that group. Models write c2 wherever they are, and D2 then drew an empty
// box named c2 beside the real one: 4 of the first 20 diagrams came apart that way.
func (s *dgStmt) pointed() {
	own := func(k *dgStmt) bool {
		return slices.Contains([]string{"sequence_diagram", "sql_table", "class"}, k.get("shape"))
	} // what's in it isn't boxes in a group
	if own(s) {
		return
	}
	same := func(a, b []string) bool { return slices.EqualFunc(a, b, strings.EqualFold) }
	has := func(all [][]string, p []string) bool {
		return slices.ContainsFunc(all, func(b []string) bool { return same(b, p) })
	}
	var described, named [][]string // the boxes there are, by their whole path, and those that only an arrow in a group names
	var look func(k *dgStmt, in []string)
	look = func(k *dgStmt, in []string) {
		for i := range k.kids {
			if x := &k.kids[i]; len(x.ids) == 1 {
				p := slices.Concat(in, x.ids[0])
				for n := len(in) + 1; n <= len(p); n++ {
					described = append(described, p[:n])
				}
				if !own(x) {
					look(x, p)
				}
			}
		}
	}
	look(s, nil)
	// where the arrow stands and outwards from there, else the one place in the diagram that has it
	meant := func(all [][]string, p, in []string) (found []string) {
		for n := len(in); n >= 0; n-- {
			if q := slices.Concat(in[:n], p); has(all, q) {
				return q
			}
		}
		for _, b := range all {
			if len(b) > len(p) && same(b[len(b)-len(p):], p) && !same(b, found) {
				if found != nil {
					return nil // two have it: who knows which
				}
				found = b
			}
		}
		return found
	}
	var out []dgStmt // arrows that lead out of their group: they stand outside then, with whole paths
	var point func(k *dgStmt, in []string)
	point = func(k *dgStmt, in []string) {
		for i := range k.kids {
			if x := &k.kids[i]; len(x.ids) == 1 && !own(x) {
				point(x, slices.Concat(in, x.ids[0]))
			}
		}
		kept := k.kids[:0]
		for _, x := range k.kids {
			inside := true
			for i, p := range x.ids {
				if len(x.ids) == 1 {
					break
				}
				q := meant(described, p, in)
				if q == nil && len(in) == 0 {
					q = meant(named, p, nil)
				}
				if q == nil {
					q = slices.Concat(in, p)
					if len(in) > 0 {
						named = append(named, q)
					}
				}
				x.ids[i] = q
				inside = inside && len(q) > len(in) && same(q[:len(in)], in)
			}
			if !inside {
				out = append(out, x)
				continue
			}
			if len(x.ids) > 1 {
				for i, q := range x.ids {
					x.ids[i] = q[len(in):]
				}
			}
			kept = append(kept, x)
		}
		k.kids = kept
	}
	point(s, nil)
	s.kids = append(s.kids, out...)
}

// ---------- writing it out ----------

// dgLines is how many letters stand in a line of a box's words and of an arrow's. In a chat as narrow as a phone they're
// shorter, or a diagram gets so wide that it's shown too small to read.
type dgLines struct{ box, arrow int }

func dgLinesFor(wide int) dgLines {
	if wide < 520 {
		return dgLines{18, 14}
	}
	return dgLines{28, 22}
}

// text is the statement's inside as D2 takes it, for a chat that is wide pixels wide.
func (s dgStmt) text(wide int) string {
	var b strings.Builder
	s.write(&b, "", dgLinesFor(wide))
	return b.String()
}

func (s dgStmt) write(b *strings.Builder, pad string, l dgLines) {
	for _, x := range s.sets {
		v := x.value
		if strings.HasSuffix(x.key, ".label") {
			v = dgQuote(v, l.arrow)
		}
		b.WriteString(pad + x.key + ": " + v + "\n")
	}
	for _, k := range s.kids {
		b.WriteString(pad)
		for i, p := range k.ids {
			if i > 0 {
				b.WriteString(" " + k.ops[i-1] + " ")
			}
			for j, id := range p {
				if j > 0 {
					b.WriteString(".")
				}
				b.WriteString(dgQuote(id, 0))
			}
		}
		if wide := map[bool]int{true: l.box, false: l.arrow}[len(k.ids) == 1]; k.label != "" {
			b.WriteString(": " + dgQuote(k.label, wide))
		} else if last := k.ids[0][len(k.ids[0])-1]; len(k.ids) == 1 && len(k.sets)+len(k.kids) == 0 && utf8.RuneCountInString(last) > l.box {
			b.WriteString(": " + dgQuote(last, wide)) // a long name that is the words
		}
		if len(k.sets)+len(k.kids) > 0 {
			b.WriteString(" {\n")
			if shape := k.get("shape"); len(k.kids) > 0 && shape != "sql_table" && shape != "class" && shape != "sequence_diagram" {
				b.WriteString(pad + "  label.near: top-left\n" + pad + "  style.font-size: 18\n") // a group's name: small and in the corner, since arrows into it run through its middle
			}
			k.write(b, pad+"  ", l)
			b.WriteString(pad + "}")
		}
		b.WriteString("\n")
	}
}

// dgQuote is a name or label in quotes, its lines at most wide letters long where its words allow (0: one line).
func dgQuote(s string, wide int) string {
	if wide > 0 {
		s = wrapWords(s, wide)
	}
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`, `$`, `\$`, "\n", `\n`).Replace(s) + `"`
}

// wrapWords breaks a label into lines of about wide letters. Japanese and Chinese have no spaces to break at and
// letters twice as wide, so those are broken anywhere.
func wrapWords(s string, wide int) string {
	var out []string
	for _, l := range strings.Split(s, "\n") {
		if cells(l) <= wide+4 { // a word on a line of its own looks worse
			out = append(out, l)
			continue
		}
		line, n := "", 0
		for _, w := range strings.Fields(l) {
			c := cells(w)
			if n > 0 && n+1+c > wide {
				out, line, n = append(out, line), "", 0
			}
			if n > 0 {
				line, n = line+" ", n+1
			}
			for c > wide && strings.ContainsFunc(w, isWide) {
				cut, sum := 0, 0
				for i, r := range w {
					if cut = i; sum >= wide-1 {
						break
					}
					sum += runeCells(r)
				}
				if cut == 0 {
					break
				}
				out, line, n = append(out, line+w[:cut]), "", 0
				w = w[cut:]
				c = cells(w)
			}
			line, n = line+w, n+c
		}
		if line != "" {
			out = append(out, line)
		}
	}
	return strings.Join(out, "\n")
}

func isWide(r rune) bool {
	return unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Hangul)
}

func runeCells(r rune) int {
	if isWide(r) {
		return 2
	}
	return 1
}

func cells(s string) (n int) {
	for _, r := range s {
		n += runeCells(r)
	}
	return n
}

// ---------- what it's like ----------

// boxes counts its boxes and arrows, in groups too.
func (s dgStmt) boxes() (boxes, arrows int) {
	seen := map[string]bool{}
	s.each("", func(k dgStmt, in string) {
		for _, p := range k.ids {
			seen[dgKey(in, p)] = true
		}
		arrows += max(len(k.ids)-1, 0)
	})
	return len(seen), arrows
}

// each goes over a diagram's statements, the ones inside groups too. in is the path of the group one stands in.
func (s dgStmt) each(in string, f func(k dgStmt, in string)) {
	for _, k := range s.kids {
		f(k, in)
		if len(k.ids) == 1 {
			k.each(dgKey(in, k.ids[0])+"\x00", f)
		}
	}
}

func dgKey(in string, id []string) string { return in + strings.ToLower(strings.Join(id, "\x00")) }

// backAndForth says whether it's a few that send each other things in turn: no groups, five at most, and two pairs or more
// with arrows both ways. Drawn as boxes its arrows run over each other; as a sequence it reads from the top down.
func (s dgStmt) backAndForth() bool {
	if len(s.sets) > 0 {
		return false
	}
	sent, both, who, n := map[[2]string]bool{}, 0, map[string]bool{}, 0
	for _, k := range s.kids {
		if len(k.kids) > 0 {
			return false
		}
		for i := range k.ops {
			if len(k.ids[i]) > 1 || len(k.ids[i+1]) > 1 {
				return false
			}
			a, b := strings.ToLower(k.ids[i][0]), strings.ToLower(k.ids[i+1][0])
			if k.ops[i] == "<-" {
				a, b = b, a
			}
			who[a], who[b], n = true, true, n+1
			if a != b && !sent[[2]string{a, b}] {
				sent[[2]string{a, b}] = true
				if sent[[2]string{b, a}] {
					both++
				}
			}
		}
	}
	return both >= 2 && n > len(who) && len(who) <= 5 // more stand too far apart
}
