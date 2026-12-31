package main

import (
	"regexp"
	"slices"
	"strings"
	"unicode"
)

// A table that compares (hydra_table.go): open AI models beside closed ones on the well-known tests, washing machines by what three
// magazines gave them. On Dec 30 2026 one had a column "Benchmark" with another one in every row, and one for whom the row was compared with,
// so no two rows could be held against each other. And the wish to compare had become a condition: whatever no page set beside another was
// turned away.
//
// So each test is a column of its own, the same for every row, and what's compared stands in rows of one table. A program sends a plan back
// that has it otherwise, and takes out a condition that's only the wish to compare. Whoever turns a thing away for that all the same is told
// (hydra_table_reason.go).

var (
	// setAgainstWishRe is a message that wants things held against each other.
	setAgainstWishRe = regexp.MustCompile(`(?i)\b(?:compar(?:e[ds]?|ing|isons?|e[rz]|aisons?|ar|a|ación|ação|ando)|versus|vs|side[- ]by[- ]side|head[- ]to[- ]head|stacks? up|counterparts?|vergleich\w*|verglichen\w*|gegenüberstell\w*|confronta(?:re|ndo)?|confronto|paragona(?:re)?|paragone|vergelijk\w*|vergeleken)(?:\PL|$)`)
	// testsRe is what a message calls the tests that it wants them compared by.
	testsRe = regexp.MustCompile(`(?i)\b(?:benchmarks?|evals?|leaderboards?|tests?|scores?|ratings?|Tests?\pL*ergebniss?e?n?|Testnoten?|Bewertung(?:en)?|Benchmark-?\pL+|puntuaci(?:ón|ones)|valutazion[ei]|punteggi\w*)(?:\PL|$)`)

	// manyTestsRe is that where it means several: "the test that finds it" is one, and another one for each illness.
	manyTestsRe = regexp.MustCompile(`(?i)\b(?:benchmarks?|evals|leaderboards?|tests|scores|ratings|Tests?\pL*ergebnisse|Bewertungen|Benchmark-?\pL+|puntuaciones|valutazioni|punteggi)(?:\PL|$)`)

	// whichTestRe is a column that says which test a figure beside it is of, barelyScoreRe one that has a figure and doesn't say of what.
	whichTestRe   = regexp.MustCompile(`(?i)^(?:names? of (?:the )?)?(?:(?:the|main|key|shared|common|same) )*(?:benchmarks?|evals?|evaluations?|tests?|metrics?|leaderboards?|exams?)(?: (?:names?|used|suites?|sets?|shown|compared))?$`)
	barelyScoreRe = regexp.MustCompile(`(?i)^(?:(?:the|its|own|local|open|closed|frontier|rival|other|counterpart|best|top|main|overall|benchmark|test|eval|reported)(?:['’]s)? )*(?:scores?|results?|points?|benchmark|marks?)$`)
	// whomRe is a column that says whom a row is held against, and heldToRe what stands under it: "the name of the model it is compared to".
	whomRe   = regexp.MustCompile(`(?i)\b(?:compared|counterparts?|rivals?|competitors?|opponents?|equivalents?|versus|vs|against)\b|^(?:Gegenstück|Vergleichs\pL+|verglichen)`)
	heldToRe = regexp.MustCompile(`(?i)\b(?:name|which|who|whom)\b.*\b(?:compared (?:to|with|against)|(?:held|set|measured|pitted)(?: up)? against|counterparts?)\b`)
	// whichShopRe is a column that says where a price is from, and inShopsRe a message that wants the prices of several places.
	whichShopRe = regexp.MustCompile(`(?i)^(?:names? of (?:the )?)?(?:online )?(?:shops?|stores?|retailers?|sellers?|dealers?)(?: names?)?$`)
	inShopsRe   = regexp.MustCompile(`(?i)\bprices?\b.*\b(?:shops|stores|retailers|sellers|dealers)\b|\b(?:shops|stores|retailers|sellers|dealers)\b.*\bprices?\b`)
	// whichAskedRe is a message that wants to know just that: "and which benchmark each is best at".
	whichAskedRe = regexp.MustCompile(`(?i)\b(?:which|what|welche[mnrs]?|quels?|quelles?|qué|quale) (?:benchmark|test|eval|exam|rival|competitor)`)

	// scoreUnitRe is what the result of a test is given in.
	scoreUnitRe = regexp.MustCompile(`(?i)%|\b(?:(?:percent|per cent|percentage|points?|pts|scores?|ratings?|stars?|elo|marks?|grades?|index|accuracy|pass(?:ed)? rate|out of|Prozent|Punkte?n?|Sterne?n?|Noten?|pour cent|étoiles?|puntos|estrellas|por ciento|punti|stelle|per cento|punten|sterren|procent)(?:\PL|$))`)
	scoreWordRe = regexp.MustCompile(`(?i)\b(?:benchmarks?|tests?|scores?|ratings?|results?|elo|accuracy|percent|points?|stars?|pass rate)\b|\([^)]*\)`)
)

// compares is whether the message wants things held against each other.
func (p *tablePlan) compares() bool { return setAgainstWishRe.MatchString(p.asks()) }

// tested is whether a column is for what a test gave: a number in points, stars or percent that the message asks for by its word for tests. Of AI
// models it may name the test itself: "on GPQA".
func (p *tablePlan) tested(c *tableColumn) bool {
	return tableKind(c) == tableNumber && scoreUnitRe.MatchString(c.Unit) && ((testsRe.MatchString(c.Asked) || setAgainstWishRe.MatchString(c.Asked)) && testsRe.MatchString(p.asks()) || strings.EqualFold(p.Subject, "AI models") && namesOne(c.Name))
}

// picked gives the columns that whoever plans the table had to pick the words of the message that want them: "on benchmarks" names no test,
// and what the message sets against each other it calls by no name for the two kinds together.
func (p *tablePlan) picked() {
	word := func(re *regexp.Regexp) string {
		return strings.TrimFunc(re.FindString(p.asks()), func(r rune) bool { return !unicode.IsLetter(r) })
	}
	tests, wish := word(testsRe), word(setAgainstWishRe)
	for _, c := range p.Columns {
		if c == nil || strings.TrimSpace(c.Asked) != "" && wordsStand(p.asks(), c.Asked) {
			continue
		}
		switch kind := tableKind(c); {
		case kind == tableNumber && tests != "" && scoreUnitRe.MatchString(c.Unit):
			c.Asked = tests
		case kind == tableOne && wish != "" && len(c.Of) > 1 && len(c.Of) < 5 && p.names(c.Of):
			c.Asked = wish
		}
	}
}

// names is whether the message has a word of one of these: "local" of "local" and "closed".
func (p *tablePlan) names(kinds []string) bool {
	has := nameTokens(p.asks())
	return slices.ContainsFunc(nameTokens(strings.Join(kinds, " ")), func(w string) bool {
		return len(w) > 2 && !docStop[w] && slices.ContainsFunc(has, func(h string) bool { return sameStem(h, w) })
	})
}

// changing is what's wrong with columns whose content is of something else in every row: which test a figure is of, and whom a row is held
// against.
func (p *tablePlan) changing() (bad []string) {
	asks := p.asks()
	if !p.compares() && !testsRe.MatchString(asks) || whichAskedRe.MatchString(asks) {
		return nil
	}
	var which, bare, whom, shop []string
	for _, c := range p.Columns {
		if c == nil || p.ownColumn(c) {
			continue
		}
		name := strings.TrimSpace(c.Name)
		switch kind := tableKind(c); {
		case kind != tableNumber && kind != tableYear && kind != tableDate && whichTestRe.MatchString(name):
			which = append(which, name)
		case kind == tableNumber && scoreUnitRe.MatchString(c.Unit) && barelyScoreRe.MatchString(name) && !namesOne(c.Counts):
			bare = append(bare, name)
		case (kind == tableWords || kind == tableOne) && p.compares() && whichShopRe.MatchString(name) && inShopsRe.MatchString(asks):
			shop = append(shop, name)
		case kind == tableWords && p.compares() && (whomRe.MatchString(name) || heldToRe.MatchString(c.Counts)):
			whom = append(whom, name)
		}
	}
	quoted := func(names []string) string {
		for i, n := range names {
			names[i] = `"` + n + `"`
		}
		return andList(names)
	}
	const own = ". Give each of the four to six best known tests a column of its own instead, called by the test's name and the same for all rows"
	switch {
	case len(which) > 0 && (len(bare) > 0 || p.compares() && manyTestsRe.MatchString(asks)):
		s := "the column " + quoted(which) + " says which test a row's figure is of. That's another one in every row, and then no two rows can be held against each other" + own
		if len(bare) > 0 {
			s += ", and leave out " + quoted(bare)
		}
		bad = append(bad, s)
	case len(bare) > 0:
		bad = append(bad, "nobody can tell of which test "+quoted(bare)+map[bool]string{true: " is", false: " are"}[len(bare) == 1]+", so every reader would take another one"+own)
	}
	if len(shop) > 0 {
		bad = append(bad, "the column "+quoted(shop)+" says where a row's price is from. That's another place in every row, and then no two prices can be held against each other. Give each shop a price column of its own instead, called by the shop's name and the same for all rows")
	}
	if len(whom) > 0 {
		bad = append(bad, "the column "+quoted(whom)+" says whom a row is held against. Make rows of those too: let \"row\" take in both kinds, and \"belongs\" in one condition with an \"or\" in it, add a column that says which kind a row is (\"one of\", with both kinds in \"of\"), and leave this one out, with the figures that are the other's")
	}
	return bad
}

// namesOne is whether some words have the name of a test or of whoever gave it: "GPQA", "SWE-bench", "Rotten Tomatoes", and neither "Safety" nor
// "The score a boat earns".
func namesOne(s string) bool {
	before := false
	for i, w := range strings.FieldsFunc(s, func(r rune) bool { return unicode.IsSpace(r) || strings.ContainsRune(`,;:()"“”`, r) }) {
		letters := strings.TrimFunc(w, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
		up, inner, digit := startsUpper(letters), false, false
		for k, r := range letters {
			inner, digit = inner || k > 0 && unicode.IsUpper(r), digit || unicode.IsDigit(r)
		}
		if len(letters) > 1 && up && inner || digit && strings.IndexFunc(letters, unicode.IsLetter) >= 0 || up && before || before && digit {
			return true
		}
		before = up && (i > 0 || len(letters) > 3 && !docStop[strings.ToLower(letters)])
	}
	return false
}

// ---------- a test's own column ----------

// testNames is what a line has to have in it so that a figure in it is this column's test: its name without "score", and other names that
// pages use for it, but none that's only a part of it. "SWE-bench" alone may be any of three.
func (c *tableColumn) testNames() (names []string) {
	put := func(s string) {
		if s = strings.TrimSpace(strings.Join(strings.Fields(scoreWordRe.ReplaceAllString(s, " ")), " ")); len(squashed(s)) > 2 && namesOne(s) &&
			!slices.ContainsFunc(names, func(n string) bool { return strings.Contains(squashed(n), squashed(s)) }) {
			names = append(names, s)
		}
	}
	if put(c.Name); len(names) == 0 {
		return nil
	}
	for _, s := range c.Look {
		put(s)
	}
	return names
}

// ofTest is whether a line, or the site it's from, has the name of the column's test in it, however it writes that: GPQA-Diamond, GPQA Diamond.
func (c *tableColumn) ofTest(line, url string) bool {
	run, host := squashed(line), squashed(webHost(url))
	return slices.ContainsFunc(c.tests, func(name string) bool {
		n := squashed(name)
		return len(n) > 5 && strings.Contains(run, n) || wordsStand(line, name) || len(n) > 3 && strings.Contains(host, n)
	})
}

// tableResult is a row of some page with the results of several things in one test.
type tableResult struct {
	tableLine
	of *tableThing // whose page it is
}

// noteResults keeps such rows of a page that was fetched for a thing: whoever made one boat sets it beside five others, and what those got is
// said on none of their own pages.
func (r *tableRun) noteResults(t *tableThing, pages []*tablePage) {
	for k, c := range r.p.Columns {
		if len(c.tests) == 0 {
			continue
		}
		var got []tableResult
		for _, p := range pages {
			for _, l := range p.lines {
				if strings.Count(l, " | ") > 1 && c.ofTest(l, "") {
					r.forms.Store(p.url, p.form)
					got = append(got, tableResult{tableLine{l, p.url}, t})
				}
			}
		}
		if len(got) > 0 {
			r.mu.Lock()
			if r.results == nil {
				r.results = map[int][]tableResult{}
			}
			r.results[k] = append(r.results[k], got...)
			r.mu.Unlock()
		}
	}
}

// elsewhere is the rows on other things' pages that have a result of this one, for tests of which its own lines say nothing.
func (r *tableRun) elsewhere(t *tableThing, cols []int, own []tableLine) (out []tableLine) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, k := range cols {
		c := r.p.Columns[k]
		if len(r.results[k]) == 0 || slices.ContainsFunc(own, func(l tableLine) bool {
			return c.ofTest(l.text, l.url) && (t.headsRow(l.text) || len(t.ownCells(l.text)) > 0)
		}) {
			continue
		}
		n := 0
		for _, x := range r.results[k] {
			if x.of != t && n < 2 && len(out) < 8 && len(t.ownCells(x.text)) > 0 && !slices.Contains(out, x.tableLine) {
				out, n = append(out, x.tableLine), n+1
			}
		}
	}
	slices.SortStableFunc(out, func(a, b tableLine) int { return strings.Compare(a.url, b.url) }) // each page under its name once
	return out
}

// withoutShares is a test's figures as they count: one page writes 88.2% and the next 88.2, and both mean the same.
func (c *tableColumn) withoutShares(all []tableAmount) []tableAmount {
	if c.scored {
		for i := range all {
			if all[i].unit.of == "a share" && all[i].unit.times == 1 {
				all[i].unit = tableUnit{}
			}
		}
	}
	return all
}

// ---------- the wish to compare is no condition ----------

var (
	// setBesideRe is a sign that a condition is only the wish to compare: that it has a counterpart, or stands beside one on a page.
	setBesideRe = regexp.MustCompile(`(?i)\bcounterparts?\b|\bcompar(?:e[ds]?|ing|isons?|able)\b|\bside[- ]by[- ]side\b|\bhead[- ]to[- ]head\b|\b(?:on|in|from) the same (?:page|source|site|benchmarks?|tests?|leaderboards?)\b|\bshar(?:e[ds]?|ing)(?: an?| any| some| the same)? (?:\S+ )?(?:benchmarks?|tests?)\b|\bin common\b|\b(?:sold|offered|listed|available|priced) (?:in|at|by) (?:all|both|each|every|several|more than one)\b|\bvergleich\pL*|\bverglichen|\bGegenstück\pL*|\bnebeneinander\b|\bcomparé\pL*|\bcôte à côte\b|\bcomparad\pL*|\bconfrontat\pL*|\bvergeleken\b`)
	// resultsRe is one that wants a result of it published somewhere. An empty cell says that nobody did.
	resultsRe = regexp.MustCompile(`(?i)\b(?:benchmarks?|evals?|scores?|ratings?|test results?|results|leaderboards?)\b`)
	thereRe   = regexp.MustCompile(`(?i)\b(?:published|reported|reports?|available|public|publicly|given|listed|lists?|shown?|shows|known|exists?|stated|present|found|has|have|having|with|without|no|not|any|never|none|only|missing|lacks?|lacking|measured|tested|evaluated|appears?|mentioned|named)\b`)
	soMuchRe  = regexp.MustCompile(`(?i)\d|\b(?:at least|at most|more than|less than|over|under|above|below|minimum|maximum|higher|lower|better|best|top)\b`)
	// alsoRe is how a line begins that lets the other side in: "or a closed model that they're compared with". Further on eitherRe says so, unless the
	// line is about results: "scores for both are published" lets nobody in.
	alsoRe   = regexp.MustCompile(`(?i)^\W*(?:or|also|even|plus|and|auch|oder|sowohl|aussi|ou|también|anche)\b`)
	eitherRe = regexp.MustCompile(`(?i)\b(?:also|too|as well|themselves|itself|either|both|or (?:an?|one|the|its|their|any))\b`)
	// Where a sentence can be cut: at a clause of its own, or at what hangs on the words before it.
	clauseRe      = regexp.MustCompile(`(?i)\s*[,;(–—]\s*(?:and |but |or )?|\s+(?:and|but|that|which|whose|who|where|when|und|die|der|das|qui|que|dont|et|y|che|e)\s+|\s+(?:with|without|on|in|against|beside|as|for|by|compared|it(?:['’]s| is)|they(?:['’]re| are)|(?:the|a|an) \S+ (?:ones?|models?|things?) (?:is|are)|mit|ohne|auf|avec|sans|sur|con|sin|senza|su)\s+`)
	hangsOnRe     = regexp.MustCompile(`(?i)^\s+(?:with|without|on|in|against|beside|as|for|by|compared|mit|ohne|auf|avec|sans|sur|con|sin|senza|su)\s+$`)
	onlyResultsRe = regexp.MustCompile(`(?i)\b(?:benchmarks?|evals?|scores?|ratings?|tests?|results?|leaderboards?|it|its|they|their|the|a|an|is|are|has|have|been|any|some|all|no|not)\b`)
	// aPageRe is what looks like a row and is a page: "comparison sites" stay out.
	aPageRe = regexp.MustCompile(`(?i)\b(?:comparison|benchmark|leaderboard|test)s? (?:pages?|sites?|articles?|tables?|charts?|tools?|suites?)\b|^(?:the )?(?:benchmarks?|tests?|leaderboards?)(?: themselves)?$`)
)

// onlyCompares is whether some words want no more than that a thing can be compared. A result with a figure or a name of the message in it is a
// condition of its own: "a rating of four stars or more".
func (p *tablePlan) onlyCompares(s string) bool {
	return setBesideRe.MatchString(s) || resultsRe.MatchString(s) && thereRe.MatchString(s) && !soMuchRe.MatchString(s) && len(p.namesIn(s)) == 0
}

// letsBoth is whether a condition lets the other side of a comparison in.
func letsBoth(s string) bool {
	return alsoRe.MatchString(s) || eitherRe.MatchString(s) && !resultsRe.MatchString(s)
}

// withoutWish is a condition without what's only the wish to compare in it: "an open model that has a counterpart on the same benchmarks" is an
// open model. "" when nothing else is left.
func (p *tablePlan) withoutWish(s string) string {
	if letsBoth(s) {
		return s
	}
	signs := setBesideRe.FindAllStringIndex(s, -1) // "side by side" isn't cut at its "by"
	at := slices.DeleteFunc(clauseRe.FindAllStringIndex(s, -1), func(m []int) bool {
		return slices.ContainsFunc(signs, func(x []int) bool { return m[0] > x[0] && m[1] < x[1] })
	})
	cut := func(i int) string { // the piece behind the i-th cut
		to := len(s)
		if i+1 < len(at) {
			to = at[i+1][0]
		}
		return s[at[i][0]:to]
	}
	head := s
	if len(at) > 0 {
		head = s[:at[0][0]]
	}
	if p.onlyCompares(head) || squashed(onlyResultsRe.ReplaceAllString(head, "")) == "" { // "benchmark scores | compared side by side"
		return ""
	}
	out, gone := head, false
	for i := range at {
		if gone = p.onlyCompares(cut(i)) || gone && hangsOnRe.MatchString(s[at[i][0]:at[i][1]]); !gone {
			out += cut(i)
		}
	}
	return strings.TrimRight(out, " ,;:(–—-")
}

// notToCompare takes the wish to compare out of what belongs in a table and out of what a row is. What nobody holds against another belongs all
// the same: its cells are empty then. Where the message itself wants only those that have a result, that's a condition as any other.
func (p *tablePlan) notToCompare() {
	if !p.compares() || p.onlyThose() {
		return
	}
	var in []string
	for _, s := range p.Belongs {
		if s = p.withoutWish(s); s != "" {
			in = append(in, s)
		}
	}
	p.Belongs = in
	p.Out = slices.DeleteFunc(p.Out, func(s string) bool { return p.onlyCompares(s) && !aPageRe.MatchString(s) })
	if s := p.withoutWish(strings.TrimRight(p.Row, ". ")); len(strings.Fields(s)) > 3 {
		p.Row = sentence(s)
	}
}

// eitherSide makes one condition of two that each let in one of the kinds a table sets against each other: nothing is both a sailing boat and a
// motor boat, and readers want every condition met.
func (p *tablePlan) eitherSide() {
	if !p.compares() {
		return
	}
	for _, c := range p.Columns {
		if c == nil || tableKind(c) != tableOne || len(c.Of) < 2 {
			continue
		}
		side := func(s string) (which int) { // the only kind that a condition names, -1 for none or several
			which = -1
			for i, o := range c.Of {
				if slices.ContainsFunc(nameTokens(o), func(w string) bool {
					return len(w) > 2 && !docStop[w] && strings.Count(" "+strings.Join(nameTokens(strings.Join(c.Of, " ")), " ")+" ", " "+w+" ") == 1 && slices.ContainsFunc(nameTokens(s), func(x string) bool { return sameStem(x, w) })
				}) {
					if which >= 0 {
						return -1
					}
					which = i
				}
			}
			return which
		}
		first, named := -1, map[int]bool{}
		var out []string
		for _, s := range p.Belongs {
			switch k := side(s); {
			case k < 0 || named[k]:
				out = append(out, s)
			case first < 0:
				first, named[k] = len(out), true
				out = append(out, s)
			default:
				named[k] = true
				out[first] = strings.TrimRight(out[first], " .,;") + ", or " + orRe.ReplaceAllString(s, "")
			}
		}
		p.Belongs = out
	}
}

var orRe = regexp.MustCompile(`(?i)^\W*(?:(?:or|also|and|oder|auch|ou|aussi|o|también|anche)\s+)+`)

// onlyThose is whether the message wants only things with a result: "compare only boats that have a crash test".
func (p *tablePlan) onlyThose() bool {
	words := strings.Fields(p.asks())
	kind := nameTokens(p.One)
	for i, w := range words {
		if !onlyRe.MatchString(w) {
			continue
		}
		for _, x := range words[i+1 : min(i+4, len(words))] {
			if thoseRe.MatchString(x) || slices.ContainsFunc(kind, func(k string) bool { return sameStem(squashed(x), k) || squashed(x) == k+"s" }) {
				return resultsRe.MatchString(strings.Join(words[i:min(i+16, len(words))], " ")) || setBesideRe.MatchString(strings.Join(words[i:min(i+16, len(words))], " "))
			}
		}
	}
	return false
}

var (
	onlyRe  = regexp.MustCompile(`(?i)^\W*(?:only|just|solely|nur|ausschließlich|seulement|uniquement|solo|sólo|soltanto|alleen)\W*$`)
	thoseRe = regexp.MustCompile(`(?i)^(?:those|ones|diejenigen|solche|ceux|celles|los|las|quelli|quelle)\W*$`)
)
