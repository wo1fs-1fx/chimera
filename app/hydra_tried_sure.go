package main

// What's wrong with a page that is tried out (hydra_tried_round.go), as far as a program can be sure of it: an error the page
// throws or a promise it leaves, code among the words a person reads, a page wider than a narrow window, and one that stops
// answering. Nothing about how it looks or what it means. On Dec 29 2026 all five faults of these kinds were real, and of the
// five that two models had agreed on none was there; "mending" those lost two things that had worked.
//
// So a doubt is always the page's: what a hidden browser or the network brings about isn't its fault, a word like "undefined"
// that stands in its own files was put there by somebody, and in a page about code all of them may be meant.

import (
	"fmt"
	"html"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// triedFault is one thing that's wrong, and how to get there.
type triedFault struct {
	Kind   string      // broke, stuck, words or wide
	Key    string      // the same for the same fault, wherever its line has moved to
	What   string      // what happened, for the model: with the line
	Short  string      // and for the person
	Steps  []triedStep // what was done to a page that had just been opened
	Narrow bool        // in the narrow window
	Load   bool        // as it opened
	ways   [][]triedStep
}

// rank is the order they're told in.
func (f *triedFault) rank() int {
	return slices.Index([]string{"broke", "stuck", "words", "wide"}, f.Kind)
}

// finds keeps a fault, the first way that led to it.
func (r *triedRound) finds(x *triedRig, w *triedWalk, f *triedFault) {
	f.Narrow, f.Steps, f.Load, f.ways = w.Narrow, slices.Clone(w.Steps), len(w.Steps) == 0, slices.Clone(w.ways)
	w.Found, w.FoundAt = append(w.Found, f.Key), append(w.FoundAt, len(w.Steps))
	r.mu.Lock()
	defer r.mu.Unlock()
	i := slices.IndexFunc(r.Faults, func(o *triedFault) bool { return o.Key == f.Key })
	if i < 0 {
		r.Faults = append(r.Faults, f)
	} else if r.Faults[i].Narrow && !f.Narrow { // at both sizes: then it isn't about the window
		r.Faults[i] = f
	}
}

// look goes through what there is after something was done, and says whether that broke the page.
func (r *triedRound) look(x *triedRig, w *triedWalk, a triedAfter, m pageMark) (broke bool) {
	r.mu.Lock()
	src, odd := make(map[string]string, len(r.src)), r.odd
	for k, v := range r.src {
		src[k] = v
	}
	r.mu.Unlock()
	last := triedStep{}
	if n := len(w.Steps); n > 0 {
		last = w.Steps[n-1]
	}
	thrown, elsewhere := x.thrown(m)
	if elsewhere {
		r.fails("it needs what a page has only where it belongs, not in the chat")
		return true
	}
	if own := x.lacksOwn(); own != "" && len(w.Steps) == 0 { // whatever it's for doesn't work, and no error tells of it
		name, _, _ := strings.Cut(own, ": ")
		r.finds(x, w, &triedFault{Kind: "broke", Key: lacksKey + name, What: "the page asks for a file it's made of, and doesn't get it: " + own, Short: "a file it's made of wasn't there"})
	}
	for _, e := range thrown {
		broke = true
		if key := r.page.errorKey(e, src); !slices.Contains(w.Found, key) {
			r.finds(x, w, &triedFault{Kind: "broke", Key: key, What: "script error: " + r.page.quotedError(e, src) + x.lacksFiles(), Short: brokeShort(last)})
		}
	}
	if !odd {
		for _, o := range a.Wrong {
			if key := "words " + plainNumbers(o.Css+" "+o.Bit); oddWords(o, src) && !slices.Contains(w.Found, key) {
				r.finds(x, w, &triedFault{Kind: "words", Key: key, What: oddSaid(o, src, r.page), Short: "it showed “" + shortLine(o.Bit, 40) + "” among its words"})
			}
		}
	}
	if o := a.Wide; w.Narrow && o.sure() {
		if key := "wide " + firstOf(o.Tight, o.Css); !slices.Contains(w.Found, key) {
			r.finds(x, w, &triedFault{Kind: "wide", Key: key, What: o.said(src, r.page), Short: "it was too wide for a narrow window"})
		}
	}
	return broke
}

// ---------- errors ----------

// thrown are the errors the page threw since a mark that are its own. elsewhere: it needs what only the chat keeps from it, so
// what it does here says nothing of what it does where the person opens it.
func (x *triedRig) thrown(m pageMark) (out []string, elsewhere bool) {
	x.log.mu.Lock()
	defer x.log.mu.Unlock()
	for _, e := range x.log.exceptions[min(m.exceptions, len(x.log.exceptions)):] {
		switch {
		case x.page.rel != "" && onlyHereRe.MatchString(e):
			elsewhere = true
		case ownError(e) && !(x.page.held && heldMediaRe.MatchString(e)):
			out = append(out, e)
		}
	}
	return out, elsewhere
}

// onlyHereRe are errors of a page's in a folder that the person's own browser wouldn't throw: a page in the chat has no address
// of its own, so it has no database, and may not ask for a file to save to. heldMediaRe are those of a sound or a picture that
// Chimera keeps from it.
var (
	onlyHereRe  = regexp.MustCompile(`is sandboxed and lacks|is denied in this context|Sandboxed documents aren't allowed`)
	heldMediaRe = regexp.MustCompile(`NotSupportedError|EncodingError`)
)

const lacksKey = "broke lacks "

// lacksOwn is a script or a style sheet of a page in a folder that isn't where the page asks for it ("": they're all there).
// (One in a reply may stand in the block below it.)
func (x *triedRig) lacksOwn() string {
	x.log.mu.Lock()
	defer x.log.mu.Unlock()
	if x.page.rel != "" {
		for _, f := range x.log.failed {
			if ownFileRe.MatchString(f) {
				return f
			}
		}
	}
	return ""
}

var ownFileRe = regexp.MustCompile("^`[^`]+\\.(?:m?js|jsx|css)`: ")

// lacksFiles names the files of its own that the page asks for and doesn't get: what comes of that looks like something else.
func (x *triedRig) lacksFiles() string {
	x.log.mu.Lock()
	defer x.log.mu.Unlock()
	var own []string
	for _, f := range x.log.failed {
		if strings.HasPrefix(f, "`") {
			own = append(own, f)
		}
	}
	if len(own) == 0 {
		return ""
	}
	return ". The page asks for " + map[bool]string{true: "a file", false: "files"}[len(own) == 1] + " it doesn't get: " + strings.Join(own[:min(len(own), 4)], "; ")
}

// notItsDoing are errors nobody would meet in the chat: a hidden browser has no camera, no clipboard and no sound that was
// asked for, a held page has no network, and an interrupted sound or a late ResizeObserver breaks nothing.
var notItsDoing = regexp.MustCompile(`(?i)NotAllowedError|AbortError|The play\(\) request|Failed to fetch|NetworkError|Load failed|\bERR_[A-Z]+_|ResizeObserver loop|creating WebGL|WebGL (?:context|is not)|WebGL2? not|WebGPU|GPUAdapter|requestAdapter|Requested device not found|user gesture|user didn't interact|Document is not focused|Service ?Worker|getUserMedia|mediaDevices|geolocation|^Script error\.?(?: \(|$)`)

// errorPlaceRe is where an error says it happened: "… (reading 'close') (the page, line 238, column 41), in …".
var errorPlaceRe = regexp.MustCompile("^(?s:(.*?)) \\((the page|`[^`]+`|[^()\\s]+), line (\\d+), column (\\d+)")

// ownError says whether an error is one of the page's own that a person would meet too: with a line of it, or of a file of
// its folder's, somewhere on the way.
func ownError(e string) bool {
	if notItsDoing.MatchString(e) {
		return false
	}
	m := errorPlaceRe.FindStringSubmatch(e)
	if m == nil { // one in its import map has no line (page_library.go), nor has one in a script it made as it opened (Babel, of React)
		return strings.Contains(e, "import map") || madeErrorRe.MatchString(e)
	}
	own := m[2] == "the page" || strings.HasPrefix(m[2], "`")
	return own || strings.Contains(e, "called from the page, line ") || notReactRe.MatchString(e)
}

// madeErrorRe is an error in a script that has no place, and notReactRe what Babel says of React that it can't read: the page
// stays blank then.
var (
	madeErrorRe = regexp.MustCompile(`^Uncaught (?:\(in promise\) )?(?:Reference|Type|Range|Syntax)?Error: `)
	notReactRe  = regexp.MustCompile(`^Uncaught (?:\(in promise\) )?SyntaxError: \S*(?:Inline Babel script|\.[jt]sx?): `)
)

var numbersRe = regexp.MustCompile(`\d+(?:[.,]\d+)*`)

func plainNumbers(s string) string { return numbersRe.ReplaceAllString(s, "#") }

// errorKey tells an error from another by its words and by what stands on its line, which may move.
func (p triedPage) errorKey(e string, src map[string]string) string {
	m := errorPlaceRe.FindStringSubmatch(e)
	if m == nil {
		return "broke " + plainNumbers(e)
	}
	n, _ := strconv.Atoi(m[3])
	return "broke " + plainNumbers(m[1]) + " | " + strings.TrimSpace(lineOf(src[p.fileOf(m[2])], n))
}

// name is what the page's own words are kept under, and fileOf that of a file as an error names it ("the page", "`app.js`").
func (p triedPage) name() string { return firstOf(p.rel, "the page") }

func (p triedPage) fileOf(place string) string {
	if place == "the page" {
		return p.name()
	}
	return strings.Trim(place, "`")
}

func lineOf(text string, n int) string {
	if lines := scriptLines(text); n > 0 && n <= len(lines) {
		return lines[n-1]
	}
	return ""
}

// quotedError is an error with the lines it has to do with (page_play.go). A page of the folder's goes by its own name.
func (p triedPage) quotedError(e string, src map[string]string) string {
	const mark = "script error: "
	said := strings.TrimPrefix(quoteLines([]string{mark + e}, p.html)[0], mark)
	if notJSONRe.MatchString(e) { // the place is where the page begins, whoever asked for it
		said, _, _ = strings.Cut(e, " (the page, line ")
		said += ". What the page asked for came back as something else than JSON"
	}
	if m := errorPlaceRe.FindStringSubmatch(e); m != nil && strings.HasPrefix(m[2], "`") { // in a file beside the page
		n, _ := strconv.Atoi(m[3])
		col, _ := strconv.Atoi(m[4])
		if l := lineOf(src[p.fileOf(m[2])], n); strings.TrimSpace(l) != "" {
			said += fmt.Sprintf(". Line %d of %s is %s", n, m[2], inlineCode(clipLine(l, col)))
		}
	}
	return p.named(said)
}

var notJSONRe = regexp.MustCompile(`is not valid JSON|Unexpected end of JSON input`)

// named gives a page of the folder's its own name in words that say "the page".
func (p triedPage) named(s string) string {
	if p.rel == "" {
		return s
	}
	return strings.ReplaceAll(strings.ReplaceAll(s, "(the page, line", "(`"+p.rel+"`, line"), "from the page, line", "from `"+p.rel+"`, line")
}

// calledShort is what a person would call something: a card by its name, without the prices on it.
func calledShort(words string) string {
	if at := cardPriceRe.FindStringIndex(words); at != nil && at[0] >= 8 && len(words) > 24 {
		words = strings.TrimRight(words[:at[0]], " :,;·|/(★☆")
	}
	return "“" + shortLine(firstOf(words, "that"), 40) + "”"
}

var cardPriceRe = regexp.MustCompile(`(?:^|\s)[$€£¥+▲▼\s-]*(?:\d|NaN\b)`)

// brokeShort is a script error as the person is told of it.
func brokeShort(s triedStep) string {
	at := calledShort(s.Words)
	switch s.Do {
	case "":
		return "a script error as it opened"
	case "press":
		return "a script error when " + at + " was pressed"
	case "fill", "enter":
		return "a script error when something was typed in " + at
	case "pick":
		return "a script error when another choice was picked in " + at
	case "slide", "tick":
		return "a script error when " + at + " was changed"
	case "keys":
		return "a script error when keys were pressed"
	}
	return "a script error when its drawing was used"
}

// ---------- a page that hangs ----------

func stuckFault(where string, w *triedWalk) *triedFault {
	say := "the page stopped answering: a script on it runs without end"
	if where != "" {
		say += ". It was stopped in " + where
	}
	last := triedStep{}
	if n := len(w.Steps); n > 0 {
		last = w.Steps[n-1]
	}
	short := "it stopped answering as it opened"
	if last.Do != "" {
		short = "it stopped answering after " + last.said()
	}
	return &triedFault{Kind: "stuck", Key: "stuck " + last.Do + last.Css, What: say, Short: short}
}

// ---------- code among the words ----------

var (
	oddValueRe = regexp.MustCompile(`(undefined|NaN|null|Infinity)`)
	oddTagRe   = regexp.MustCompile(`(?s)<([a-z][a-z0-9]*)(\s[^<>]*)?>`)
	// code that only asks whether something is undefined says nothing of what's shown
	oddAskedRe = regexp.MustCompile(`(?:[=!]==?\s*["'` + "`" + `](?:undefined|null|NaN)["'` + "`" + `]|["'` + "`" + `](?:undefined|null|NaN)["'` + "`" + `]\s*[=!]==?|case\s+["'` + "`" + `](?:undefined|null|NaN)["'` + "`" + `])`)
	spacesRe   = regexp.MustCompile(`\s+`)
	unitsRe    = regexp.MustCompile(`[$€£¥]\s?-?Infinity|Infinity\s?(?:%|°|km|mi|kg|lb|m\b|cm|mph|k?W\b|kcal|cal\b|x\b|px\b|MB|GB|years?|days?|hours?|minutes?|min\b|sec|s\b)`)
)

// oddWords says whether words that look like code are there by mistake. What stands in the page's own files word for word was
// put there by somebody.
func oddWords(o triedOdd, src map[string]string) bool {
	text, bit := o.Text, o.Bit
	files := make([]string, 0, len(src))
	for _, s := range src {
		files = append(files, spacesRe.ReplaceAllString(s, " "))
	}
	stands := func(words string) bool {
		words = strings.TrimSpace(words)
		return words != "" && slices.ContainsFunc(files, func(s string) bool {
			return strings.Contains(s, words) || strings.Contains(s, html.EscapeString(words))
		})
	}
	switch {
	case strings.HasPrefix(bit, "[object "):
		return !stands(text)
	case strings.Contains(bit, "Invalid Date"):
		return !stands("Invalid Date")
	case strings.Contains(bit, "${"):
		name := jsWordRe.FindString(bit[strings.Index(bit, "${")+2:])
		return name != "" && madeUp(name, files) && !handles(files, `\${`, `"${`, `'${`)
	case strings.HasPrefix(bit, "{{"):
		name := jsWordRe.FindString(bit[2:])
		return name != "" && madeUp(name, scriptsOf(src)) && !handles(files, `\{\{`, `"{{"`, `'{{'`, "`{{`", `{{(`, `{{\s`)
	case strings.HasPrefix(bit, "<"):
		return oddTag(text, bit, files)
	}
	v := oddValueRe.FindStringIndex(bit)
	if v == nil {
		return false
	}
	word := bit[v[0]:v[1]]
	if word == "Infinity" && !unitsRe.MatchString(text) { // a pool, a sign, a sum by zero
		return false
	}
	at := strings.Index(text, bit) + v[0]
	if at < v[0] {
		return false
	}
	before, after := strings.Fields(text[:at]), strings.Fields(text[at+len(word):])
	near := word
	hasWord := func(s string) bool { return len(jsWordRe.FindString(s)) > 1 }
	if n := len(before); n > 0 && hasWord(before[n-1]) { // (the next but one may be a name that's filled in)
		near = before[n-1] + " " + near
	}
	if len(after) > 0 && hasWord(after[0]) && !strings.HasPrefix(text[at+len(word):], after[0]) {
		near += " " + after[0]
	}
	if near != word && (stands(near) || stands(text)) {
		return false
	}
	// Somebody meant it if the code has it as words to show.
	for _, s := range files {
		s = oddAskedRe.ReplaceAllString(s, "")
		for _, q := range []string{`"` + word + `"`, `'` + word + `'`, "`" + word + "`", ">" + word + "<"} {
			if strings.Contains(s, q) {
				return false
			}
		}
	}
	return near != word || !stands(text) || text == word || len(text) < len(word)+3
}

// scriptsOf are the scripts of a page and of its files, without {{places}} to be filled in: those are nobody's names.
func scriptsOf(src map[string]string) (out []string) {
	for name, s := range src {
		if ext := strings.ToLower(path.Ext(name)); ext == "" || isPageFile(name) || strings.HasPrefix(strings.TrimSpace(s), "<") {
			var b strings.Builder
			for _, m := range scriptTagRe.FindAllStringSubmatch(s, -1) {
				b.WriteString(m[2] + "\n")
			}
			s = b.String()
		}
		out = append(out, placesRe.ReplaceAllString(s, ""))
	}
	return out
}

var placesRe = regexp.MustCompile(`\{\{[^{}]*\}\}`)

// madeUp says whether a name is one the page's own code goes by, outside of such a sign.
func madeUp(name string, files []string) bool {
	re := regexp.MustCompile(`(?:^|[^\w$.{])` + regexp.QuoteMeta(name) + `\b\s*(?:=[^=]|:|\.|\[|,|\))`)
	return slices.ContainsFunc(files, re.MatchString)
}

func handles(files []string, signs ...string) bool {
	return slices.ContainsFunc(files, func(s string) bool {
		return slices.ContainsFunc(signs, func(q string) bool { return strings.Contains(s, q) })
	})
}

// oddTag is a tag that's read as words: one that was meant to draw something, with a look of its own or its end.
func oddTag(text, bit string, files []string) bool {
	m := oddTagRe.FindStringSubmatch(text)
	if m == nil {
		return false
	}
	looks := strings.Contains(m[2], "style=") || strings.Contains(m[2], "class=")
	if !looks && !strings.Contains(text, "</"+m[1]+">") && m[1] != "br" {
		return false
	}
	// written out as signs, it's there to be read
	return !slices.ContainsFunc(files, func(s string) bool { return strings.Contains(s, "&lt;"+m[1]) || strings.Contains(s, `\u003c`+m[1]) })
}

// oddSaid tells of it, with the lines that have to do with the place it stands in.
func oddSaid(o triedOdd, src map[string]string, p triedPage) string {
	where := map[string]string{"list": "a list offers", "field": "a field holds", "drawing": "a drawing shows"}[o.Where]
	return firstOf(where, "the page shows") + " a person this: “" + o.Text + "” (`" + o.Css + "`)" + linesNaming([]string{o.ID}, src, p, 3)
}

// linesNaming are the lines of the page's files that name one of these, as whole words: where something is made or drawn.
func linesNaming(names []string, src map[string]string, p triedPage, most int) string {
	var out []string
	files := make([]string, 0, len(src))
	for k := range src {
		files = append(files, k)
	}
	slices.Sort(files)
	for _, name := range names {
		if len(name) < 2 {
			continue
		}
		re := regexp.MustCompile(`(?:^|[^\w-])` + regexp.QuoteMeta(name) + `(?:[^\w-]|$)`)
		for _, k := range files {
			for i, l := range scriptLines(src[k]) {
				if len(l) > 4000 || len(out) >= most {
					continue
				}
				at := re.FindStringIndex(l)
				if at == nil {
					continue
				}
				in := ""
				if k != p.name() {
					in = " of `" + k + "`"
				}
				if s := fmt.Sprintf("line %d%s is %s", i+1, in, inlineCode(clipLine(l, at[0]+1))); !slices.Contains(out, s) {
					out = append(out, s)
				}
			}
		}
	}
	if len(out) == 0 {
		return ""
	}
	return ". L" + strings.TrimPrefix(strings.Join(out, "; "), "l")
}

// ---------- too wide ----------

const triedOverLeast = 10 // pixels: less is hardly seen

// sure says whether a page that sticks out of a narrow window is to be told of. A game's drawing keeps the size its script
// counts on: squeezed, it would still show, and the mouse would miss. And a document for paper is as wide as its sheets.
func (o *triedOver) sure() bool {
	return o != nil && o.Over >= triedOverLeast && !o.Drawing && !o.Paper
}

func (o *triedOver) said(src map[string]string, p triedPage) string {
	s := fmt.Sprintf("in a window %d pixels wide the page is %d pixels too wide", triedNarrow, o.Over)
	if o.Css != "" {
		what := "`" + o.Css + "`"
		if o.Text != "" {
			what = "“" + o.Text + "” (" + what + ")"
		}
		s += ": " + what + " reaches furthest to the right, so " + map[bool]string{true: "it's cut off, and nobody can get to it", false: "it's cut off or one has to go there sideways"}[o.Shut]
	}
	if o.Tight != "" {
		s += fmt.Sprintf(". The box that's too narrow for what's in it is `%s`: it's %d wide, and what's in it needs %d", o.Tight, o.In, o.Needs)
	}
	return s + cssNaming(o.Marks, src, p, 3) + ". Let it wrap, shrink or scroll in its own box there, and hide nothing for it"
}

// cssNaming are the lines that say how something looks.
func cssNaming(names []string, src map[string]string, p triedPage, most int) string {
	only := map[string]string{}
	rule := regexp.MustCompile(`^\s*(?:@media[^{]*\{\s*)?[^{};=()]*(?:\([^{};]*\)[^{};=()]*)*\{`)
	for k, text := range src {
		lines := scriptLines(text)
		for i, l := range lines {
			if !rule.MatchString(l) || strings.Contains(l, "function") || strings.Contains(l, "=>") {
				lines[i] = ""
			}
		}
		only[k] = strings.Join(lines, "\n")
	}
	return linesNaming(names, only, p, most)
}

func unescaped(rel string) string {
	if s, err := url.PathUnescape(rel); err == nil {
		return s
	}
	return rel
}
