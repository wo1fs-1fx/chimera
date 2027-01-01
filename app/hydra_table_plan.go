package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// What goes into a table from the web (hydra_table.go): which things its rows are, what counts as one and what doesn't, and
// what each column holds. A model says it from the message, and a program looks whether it's all there and whether it says
// what the message says. In the night to Dec 29 2026 "open AI models" had become "OpenAI models", and the table had one row:
// so the sentence that says what a row is may name nobody the message doesn't, and it stands in the run's block, where the
// person sees at once that they were taken wrong.

type tablePlan struct {
	Title    string         `json:"title"`
	Row      string         `json:"row"` // "Each row is one national park in Utah or Arizona."
	One      string         `json:"one"` // what one of them is called: "park"
	Belongs  []string       `json:"belongs"`
	Out      []string       `json:"out"` // what looks like one and isn't
	Many     json.Number    `json:"many"`
	Listed   []string       `json:"listed"` // the first and the last of the things, where the message lists them itself
	Subject  string         `json:"subject"`
	Columns  []*tableColumn `json:"columns"`
	Limits   []*tableLimit  `json:"limits"`
	First    tableFirstBy   `json:"first"`
	Order    string         `json:"order"`
	Corners  []string       `json:"corners"` // parts of all of them, so that several who each think of one forget nothing
	Lists    []string       `json:"lists"`
	Searches []string       `json:"searches"`

	message string
	earlier string          // the person's message before it in the chat: "now the same for Asia" takes its number, its columns and its limits from there
	several map[string]bool // those of them that mean more than one: "parks"
	firms   bool            // the rows are companies
	apart   map[string]bool // names several things have, told apart by what stands behind them in brackets (tellApart)
	kinds   map[string]bool // and those told apart by the word for what they are
	many    int             // how many rows were asked for, 0 for all there are
	kind    map[string]bool // the words that say what kind of thing it is, as nameTokens gives them
	order   int             // the column it's sorted by, -1 for the name
	up      bool            // from the smallest or the earliest on
	rank    int             // the column that says which come first, where the message wants those: "the twenty largest lakes"; else -1
	mixed   []string        // what's wrong with columns that have something else in every row (hydra_table_compare.go)
	events  bool            // the rows are things that happened, each at its own time (hydra_table_events.go)
}

// tableFirstBy is by which column the message wants the first ones, and whether that's the most of it or the least.
type tableFirstBy struct {
	Column string `json:"column"`
	By     string `json:"by"`
}

// tableLimit is what the message says a column may hold at least or at most.
type tableLimit struct {
	Column string `json:"column"`
	Least  any    `json:"least"`
	Most   any    `json:"most"`
	Asked  string `json:"asked"`

	col         int
	least, most string // "" for none: a number, or a date as far as it's said
}

const (
	tableColumnsMost = 12
	tableRepairs     = 2 // how often what a program finds goes back
	tablePlanTokens  = 2600
)

const tablePlanWords = `Today is %s. Somebody asks for a table of real things, and several computers are going to fill it in from the web, a row each. Don't fill it in. Say what goes into it, so that readers who each look up one thing and never talk to each other all do the same.

The message:
<<<
%s
>>>
%s
Take the message word by word as it stands there. Don't read a name into it that it doesn't say.

Answer with this JSON and nothing else:
{"title": "the table in two to six words",
 "row": "Each row is one ... (a short plain sentence that says back which things the message wants, and nothing of the columns)",
 "one": "what one of them is called, in one or two words without an article",
 "belongs": ["what a thing must be to stand in it, a short condition each"],
 "out": ["what looks like one and isn't"],
 "many": 0,
 "listed": [],
 "subject": "other",
 "columns": [{"name": "one to three words", "asked": "the words of the message that want it, copied", "kind": "number", "unit": "what it's measured in", "counts": "what counts as the answer, in one sentence", "look": ["words", "pages", "use"], "of": []}],
 "limits": [],
 "first": {"column": "", "by": "most"},
 "order": "the name of the column to sort it by, or empty for the names",
 "corners": ["a part of all these things, in a few words"],
 "lists": ["what an encyclopedia would call a list of them"],
 "searches": ["a web search that finds lists of them"]}

- belongs and out: only what the message says, and what its words mean to anybody. One to four each. Make up no condition of your own: whatever it turns away would be missing. That somebody wants things compared is no condition either: nothing here about having a counterpart, a published result or standing beside another on a page. Where there are doubtful ones, one of these says in a few words how it is with them, so that nobody has to decide it alone, like "also those that lie only partly in the country", "also closed ones" or "a new version of an old one counts by its own day".
- columns: one for each thing the message wants to know, in its order, and none it doesn't ask for. A thing's name and a link to its page are there without a column. If the message doesn't say what it wants to know, take the three to five facts people ask first about such things, and leave "asked" empty.
  Where the message wants things compared by tests that many of them have taken (benchmarks, ratings, test results, prices in several shops), each of those is a column of its own, the same for every row: the four to six best known ones, which you pick, each called by its own name, like "Cooper test" and "Bench press" for athletes. Never make a column that says which test a figure is of or whom a row is compared with, nor one that's only called "Score": that would be something else in every row, and then no two rows can be held against each other.
  Where the message sets one kind of thing against another, things of both kinds are rows of this one table: "row" takes in both, "belongs" does in one condition ("a sailing boat, or a motor boat"), "corners", "lists" and "searches" look for both, and one more column says which kind a row is ("one of", with both kinds in "of", and in "counts" how to tell them apart).
- kind is one of these: "words" (a few), "number", "year", "date", "yes/no", "one of" (then "of" has the answers there are), "quote" (a sentence of the page's own, copied).
  "The longest river" or "the biggest city" of each asks which one it is: that's its name, so "words". How long or big it is gets a column only where the message asks for that as well.
- unit: only for a number, what it's measured in or what it counts, one for all rows, like "km²", "US dollars" or "visitors a year". Only a unit of measure is its sign or its English name whatever the language, like "km²"; what's counted is said in the message's. Sums that run into the millions say so in it: "billion US dollars". The result of a test is in "points" when some pages give it in percent and others without a sign.
- counts: so exact that two readers write the same. Where there are several, say which one: the whole or a part of it, the newest, the first. Where it can be written in several ways, say which one: a state's name in full, not its letters. It has to stand on a page: nobody works anything out or converts it.
- look: two to six words a page may use where it says it.
- many: how many rows the message asks for. 0 when it wants all there are, or doesn't say.
- listed: only where the message itself lists one by one all the things that get a row: the first of them and the last, each copied as it stands there. Otherwise [], also where it names a few as examples or lists something else, like makers.
- subject: "AI models" or "software" if that's what the rows are, else "other".
- limits: where the message itself sets a number, a year or a day, like {"column": "Weight", "least": null, "most": 500, "asked": "under 500 grams"} or {"column": "Released", "least": "2026-09-01", "most": null, "asked": "since September 2026"}. If no column has that in it yet, make one for it, with "asked" empty: it shows that the thing belongs. Otherwise [].
- first: only where the message wants those that come first by a figure, a year or a day, like "the twenty largest lakes" or "the five oldest bridges": the name of the column that decides it, and "most" or "least" of it ("least" of the year for the oldest). If the message asks for that figure anyway, it's that column, and no second one with the same in it. If it doesn't, the column is there all the same, with "asked" empty. Whether something is among the first isn't for "belongs" or "out": the figures of all decide it in the end. Otherwise leave "column" empty.
- corners: three to six parts that make up all of them together, so that people who each think of one part forget none: by place, by time, by maker or by kind, like "those in the north" or "those from before 1950". Name no single things there.
- lists and searches: two to four each. The lists as the English Wikipedia calls them, so in English whatever language the message is in.
Write in the language of the message, but "kind" and "subject" as they stand here.

Begin your answer with the first bracket of the JSON, write it once, and stop behind its last bracket.`

const tablePlanBack = `A program read your answer. This is wrong with it:
%s
Write the whole JSON once more with this put right and everything else as it was, and nothing else.`

// tablePlanned has somebody say what goes into the table, the best one there is, and the next where that one breaks off.
// again is what was wrong with the plan before, for another one.
func (l *hydraLead) tablePlanned(again string) (*tablePlan, error) {
	l.phase("columns", 1, "")
	before := again
	if chat := firstOf(l.lately, l.before); chat != "" {
		before = "\n" + chat + tablePlanSame + "\n" + before
	}
	words := fmt.Sprintf(tablePlanWords, time.Now().Format("January 2, 2006"), shortMessage(l.goal, tableMessage), before)
	why := errors.New("no computer is there for it")
	for _, on := range firstFew(l.planners(), 3) {
		p, err := l.tablePlannedBy(on, words)
		if p != nil {
			return p, nil
		}
		if why = err; l.stopped() || errors.Is(err, errHydraTold) {
			return nil, errors.New("it was stopped")
		}
		log.Printf("hydra: %s on %s didn't say what goes into the table: %v", on.model, on.name, err)
	}
	return nil, why
}

func (l *hydraLead) tablePlannedBy(on hydraLane, words string) (kept *tablePlan, err error) {
	q := hydraPrompt{Phase: "columns", Title: "What goes into the table", Doing: "thinking", Notes: true, Words: words, Most: answerTime(on, tablePlanTokens), Tokens: tablePlanTokens}
	least, told := 0, false
	for turn := 0; ; turn++ {
		said, err := l.send(l.ctx, on, q)
		if err != nil && !errors.Is(err, errHydraLong) { // one that went on and on may have it in what it wrote
			if kept != nil && !l.stopped() && !errors.Is(err, errHydraTold) {
				return kept, nil
			}
			return nil, err
		}
		p, bad := readTablePlan(said.Text, l.goal, l.asked)
		weighs := len(bad)
		if p != nil && len(p.mixed) > 0 {
			if weighs += 2 * tableColumnsMost; told { // it was told once and stands by it
				bad = slices.DeleteFunc(bad, func(s string) bool { return slices.Contains(p.mixed, s) })
			}
			told = true
		}
		if p != nil && (kept == nil || weighs < least) {
			kept, least = p, weighs
		}
		if kept != nil {
			l.says(said.Chat, countOf(len(kept.Columns), "column", "columns"))
		}
		if kept == nil && (err != nil || turn == tableRepairs) {
			return nil, errors.New("nobody could say what goes into it")
		}
		if len(bad) == 0 || turn == tableRepairs {
			return kept, nil
		}
		l.says(said.Chat, countOf(len(bad), "thing", "things")+" to put right")
		q.Chat, q.Words = said.Chat, fmt.Sprintf(tablePlanBack, "- "+strings.Join(bad[:min(len(bad), 10)], "\n- "))
	}
}

// answerTime is how long an answer of so many tokens may take on a computer, with a minute and a half for a model that's
// loaded first or has to wait its turn. One that has said what it had to say may go on for a long time after that.
func answerTime(on hydraLane, tokens int) time.Duration {
	speed := on.speed
	if speed <= 0 {
		speed = 30
	}
	return min(max(time.Duration(float64(tokens)/speed*float64(time.Second)), 45*time.Second)+90*time.Second, hydraMost)
}

// readTablePlan reads a plan and says what's wrong with it. nil: nothing can be made of it.
func readTablePlan(answer, message string, before ...string) (*tablePlan, []string) {
	earlier := strings.Join(before, "\n")
	p := &tablePlan{message: message, earlier: earlier}
	all := jsonObjects(answer)
	for i := len(all) - 1; i >= 0; i-- { // one who thinks better of it writes it again, and the last counts
		if readTableJSON(all[i], p) && len(p.Columns) > 0 {
			break
		}
		*p = tablePlan{message: message, earlier: earlier}
	}
	if len(p.Columns) == 0 {
		return nil, []string{"it can't be read as JSON"}
	}
	p.limitDays()
	p.picked()
	p.mixed = p.changing()
	bad := append(p.faults(), p.mixed...)
	if p.tidy(); p.Row == "" || len(p.Columns) == 0 {
		return nil, bad
	}
	return p, bad
}

// jsonObjects is every whole object that stands by itself in some words.
func jsonObjects(s string) (out []string) {
	from, depth, quoted := -1, 0, false
	for i := 0; i < len(s); i++ {
		switch c := s[i]; {
		case quoted:
			if c == '\\' {
				i++
			} else if c == '"' {
				quoted = false
			}
		case c == '"' && depth > 0:
			quoted = true
		case c == '{':
			if depth++; depth == 1 {
				from = i
			}
		case c == '}' && depth > 0:
			if depth--; depth == 0 {
				out = append(out, s[from:i+1])
			}
		}
	}
	return out
}

var strayCommaRe = regexp.MustCompile(`,(\s*[}\]])`)

// readTableJSON is readJSONOf for one that a comma too many or a number in quotes mustn't spoil.
func readTableJSON(answer string, into *tablePlan) bool {
	if readJSONOf(answer, into) {
		return true
	}
	msg := into.message
	*into = tablePlan{message: msg}
	var loose map[string]any
	if !readJSONOf(strayCommaRe.ReplaceAllString(answer, "$1"), &loose) {
		return false
	}
	for k, v := range loose { // a word where a list or a figure belongs
		switch k {
		case "belongs", "out", "corners", "lists", "searches", "listed":
			if s, ok := v.(string); ok {
				loose[k] = []string{s}
			}
		case "many":
			if s, ok := v.(string); ok {
				n, _ := strconv.Atoi(strings.TrimSpace(s))
				loose[k] = n
			} else if v == nil {
				loose[k] = 0
			}
		case "columns":
			cols, _ := v.([]any)
			for _, c := range cols {
				c, _ := c.(map[string]any)
				for _, f := range []string{"look", "of"} {
					if s, ok := c[f].(string); ok {
						c[f] = []string{s}
					}
				}
			}
		}
	}
	b, err := json.Marshal(loose)
	return err == nil && json.Unmarshal(b, into) == nil
}

var (
	tableOwnColumn = regexp.MustCompile(`(?i)^(?:name|names|title|link|links|page|web ?page|url|website|web ?site|source|sources|address of its page)$`)
	listOnRe       = regexp.MustCompile(`(?i)^\s*(?:english )?wikipedia\s*[:\-–]\s*|\s*(?:\(wikipedia\)|(?:on|from|[-–]) wikipedia)\s*$`)
	rowOfRe        = regexp.MustCompile(`(?i),[^,]*\b(?:its names?|the message|the table|columns?|asks? (?:for|about)|asked (?:for|about))\b.*$`) // what a sentence about the rows says of the plan
	convertRe      = regexp.MustCompile(`(?i)[,;]?\s*(?:and\s+)?(?:in the currency|not (?:a |an )?convert|no conver|without conver)[^,;.]*`)      // the unit says which currency
	rowOneRe       = regexp.MustCompile(`^(?:One|An?|A single) `)
	exampleRe      = regexp.MustCompile(`(?i)[,;:]?\s*(?:e\.\s?g\.|for example|such as|like)\s.*$`)
	articleRe      = regexp.MustCompile(`(?i)^(?:an?|the|one)\s+`)
	rowModelRe     = regexp.MustCompile(`(?i)\b(?:a\.?i\.?|language|open|chat|image|video|speech|vision|coding)[- ]+models?\b|\bllms?\b|\bKI-Modelle?\b`)
	tableModelsRe  = regexp.MustCompile(`(?i)\b(?:a\.?i\.?|llms?|language models?|neural|machine learning|open[- ]?weights?|diffusion|hugging ?face|transformers?)\b`)
	tableSoftware  = regexp.MustCompile(`(?i)\b(?:software|programs?|apps?|librar(?:y|ies)|frameworks?|packages?|tools?|repos?(?:itor(?:y|ies))?|open[- ]?source|github|plug-?ins?|extensions?|editors?|databases?|browsers?|operating systems?|engines?)\b`)
)

// tablePlanSame is said where a chat came before: with it the six largest lakes were six for another country in eight of eight tries, without
// it in six. It names no place, or that one gets into the table.
const tablePlanSame = `
This message may only say what is different now ("the same for another place", "in feet as well"). Then all the rest is as the person had asked before: how many rows and which come first, the columns, and the limits. Put that into the plan as if this message said it.
`

// asks is all that a plan may go by: the message, and what the person had asked before it.
func (p *tablePlan) asks() string {
	if p.earlier == "" {
		return p.message
	}
	return p.message + "\n" + p.earlier
}

// elidedRe is a short word that French and Italian write onto the next one: "l'année", "d'employés", "dell'azienda".
var elidedRe = regexp.MustCompile(`(?i)\b(?:[cdjlmnst]|qu|un|dell|all|dall|nell|sull|quest)['’]`)

// faults is what a program finds wrong with a plan as it came, each in words for whoever wrote it.
func (p *tablePlan) faults() (bad []string) {
	asks := p.asks()
	has := append(nameTokens(asks), nameTokens(elidedRe.ReplaceAllString(asks, " "))...)
	inMessage := func(words string) bool {
		if wordsStand(asks, words) { // word for word, "l'année de fondation"
			return true
		}
		ws, n := docTokens(words), 0
		for _, w := range ws {
			for _, k := range nameTokens(w) {
				if slices.ContainsFunc(has, func(h string) bool { return sameStem(h, k) }) {
					n++
					break
				}
			}
		}
		return len(ws) > 0 && 10*n >= 7*len(ws)
	}
	if len(strings.Fields(p.Row)) < 4 {
		bad = append(bad, `"row" isn't a sentence that says what each row is`)
	}
	for _, w := range strangeNames(p.Row, asks) {
		if squash := squashed(w); !strings.Contains(squashed(asks), squash) {
			bad = append(bad, fmt.Sprintf(`"row" speaks of %q, and the message doesn't: say it with what the message says`, w))
		} else {
			bad = append(bad, fmt.Sprintf(`"row" speaks of %q, which the message writes as separate words: that means something else. Take them as they stand there`, w))
		}
	}
	if len(p.Belongs) == 0 {
		bad = append(bad, `"belongs" says nothing`)
	}
	if n := len(p.Listed); n > 1 && (len(wordPlaces(p.message, strings.TrimSpace(p.Listed[0]))) == 0 || len(wordPlaces(p.message, strings.TrimSpace(p.Listed[n-1]))) == 0) {
		bad = append(bad, fmt.Sprintf(`"listed" has %q and %q, and the message doesn't write them like that: copy both as they stand there, or leave it empty`, shortLine(p.Listed[0], 60), shortLine(p.Listed[n-1], 60)))
	}
	needed := p.needed()
	seen, asked := map[string]bool{}, 0
	for _, c := range p.Columns {
		if c != nil && c.Asked != "" && inMessage(c.Asked) {
			asked++
		}
	}
	own := 0
	for i, c := range p.Columns {
		if c == nil || strings.TrimSpace(c.Name) == "" {
			bad = append(bad, fmt.Sprintf("column %d has no name", i+1))
			continue
		}
		name := strings.TrimSpace(c.Name)
		if p.ownColumn(c) {
			continue // it's there by itself
		}
		own++
		if seen[squashed(name)] {
			bad = append(bad, fmt.Sprintf("two columns are called %q", name))
		}
		seen[squashed(name)] = true
		kind := tableKind(c)
		switch {
		case kind == "":
			bad = append(bad, fmt.Sprintf("the kind %q of the column %q is none of: %s", c.Kind, name, strings.Join(tableKinds, ", ")))
		case kind == tableNumber && strings.TrimSpace(c.Unit) == "":
			bad = append(bad, fmt.Sprintf("the column %q is a number and has no unit", name))
		case strings.EqualFold(c.Kind, tableOne) && len(c.Of) < 2:
			bad = append(bad, fmt.Sprintf(`the column %q is "one of", and "of" doesn't say of what`, name))
		}
		if strings.TrimSpace(c.Counts) == "" {
			bad = append(bad, fmt.Sprintf(`the column %q has no "counts"`, name))
		}
		switch {
		case c.Asked != "" && !inMessage(c.Asked):
			bad = append(bad, fmt.Sprintf(`the column %q has %q for "asked", and that isn't in the message`, name, shortLine(c.Asked, 60)))
		case c.Asked == "" && asked > 0 && !needed[squashed(name)]:
			bad = append(bad, fmt.Sprintf("the message doesn't ask for the column %q", name))
		}
	}
	if own == 0 {
		bad = append(bad, `"columns" has none`)
	} else if own > tableColumnsMost {
		bad = append(bad, fmt.Sprintf(`"columns" has %d, and %d is the most`, own, tableColumnsMost))
	}
	if s := strings.TrimSpace(p.First.Column); s != "" {
		at := slices.IndexFunc(p.Columns, func(c *tableColumn) bool { return c != nil && squashed(c.Name) == squashed(s) })
		if at < 0 {
			bad = append(bad, fmt.Sprintf(`"first" goes by %q, and there's no such column`, s))
		} else if !measuredKind(tableKind(p.Columns[at])) {
			bad = append(bad, fmt.Sprintf(`"first" goes by %q, and that's no number, year or day`, s))
		}
	}
	for _, x := range p.Limits {
		if x == nil || limitSaid(x.Least)+limitSaid(x.Most) == "" { // the form, filled in with nothing
			continue
		}
		if strings.TrimSpace(x.Column) == "" {
			bad = append(bad, fmt.Sprintf("the limit %q has no column: make one that holds it, and name it there", firstOf(x.Asked, limitSaid(x.Least), limitSaid(x.Most))))
			continue
		}
		at := slices.IndexFunc(p.Columns, func(c *tableColumn) bool { return c != nil && squashed(c.Name) == squashed(x.Column) })
		if at < 0 {
			bad = append(bad, fmt.Sprintf(`a limit is on %q, and there's no such column: add it to "columns"`, x.Column))
			continue
		}
		for _, v := range []any{x.Least, x.Most} {
			if s := limitSaid(v); s != "" && !p.Columns[at].saidIn(asks, s) {
				bad = append(bad, fmt.Sprintf("the limit %s on %q isn't in the message: leave it out, or put what it stands for under \"belongs\"", s, x.Column))
			}
		}
	}
	return bad
}

// limitDays gives a day the message sets as a limit a column that holds it, where a plan has none: "since September 2026".
func (p *tablePlan) limitDays() {
	for _, x := range p.Limits {
		if x == nil {
			continue
		}
		s := firstOf(limitSaid(x.Least), limitSaid(x.Most))
		if d := datesIn(s); len(d) == 0 || len(d[0]) < 7 || !strings.HasPrefix(s, d[0]) || !(&tableColumn{Kind: tableDate}).saidIn(p.asks(), s) {
			continue
		}
		x.Column = firstOf(strings.TrimSpace(x.Column), "Date")
		if !slices.ContainsFunc(p.Columns, func(c *tableColumn) bool { return c != nil && squashed(c.Name) == squashed(x.Column) }) {
			p.Columns = append(p.Columns, &tableColumn{Name: x.Column, Kind: tableDate, Counts: "the day, or as much of it as a page says", Look: []string{"released", "published", "announced", "launched", "online", "date"}})
		}
	}
}

// needed is the columns that have to be there although nobody asks for them: what decides which come first, and what the
// message sets a limit on.
func (p *tablePlan) needed() map[string]bool {
	need := map[string]bool{}
	if s := squashed(p.First.Column); s != "" {
		need[s] = true
	}
	for _, x := range p.Limits {
		if x == nil {
			continue
		}
		i := slices.IndexFunc(p.Columns, func(c *tableColumn) bool { return c != nil && squashed(c.Name) == squashed(x.Column) })
		if i >= 0 && slices.ContainsFunc([]any{x.Least, x.Most}, func(v any) bool { s := limitSaid(v); return s != "" && p.Columns[i].saidIn(p.asks(), s) }) {
			need[squashed(x.Column)] = true
		}
	}
	return need
}

// measuredKind is whether what a column holds has a first and a last.
func measuredKind(kind string) bool {
	return kind == tableNumber || kind == tableYear || kind == tableDate
}

var (
	aYearRe = regexp.MustCompile(`(?i)^\W*(?:calendar )?(?:year|jahr|jahreszahl|année|an|año|ano|anno|jaar)\W*$`)
	anAgeRe = regexp.MustCompile(`(?i)\b(?:ages?|aged|old|alter|âge|edad|età|idade|leeftijd|life ?(?:span|time|expectancy)|lebens\w*|duration|dauer|durée|duración|durata|how long|lasts?|lasted|how many|wie viele|combien|cu[aá]ntos|quanti|hoeveel|warranty|guarantee|half-life|\w+(?:zeit|duur|tijd))\b`)
)

// tableKind is a column's kind, also where a model has a word of its own for it; "" for none. A number that's measured in "Jahr" is a year: the
// first ascents of the highest mountains were all sent back, since nothing says what 1862 is measured in.
func tableKind(c *tableColumn) string {
	k := kindSaid(c)
	if k == tableNumber && aYearRe.MatchString(c.Unit) && !anAgeRe.MatchString(c.Name+" "+c.Asked+" "+c.Counts) {
		return tableYear
	}
	return k
}

func kindSaid(c *tableColumn) string {
	k := strings.ToLower(strings.TrimSpace(c.Kind))
	switch k {
	case "text", "string", "name", "":
		return tableWords
	case "integer", "float", "amount", "money", "price", "currency", "count", "numeric", "measure":
		return tableNumber
	case "boolean", "bool", "yes-no", "yes or no", "yesno":
		return tableYesNo
	case "choice", "category", "enum", "one-of", "oneof":
		return tableOne
	case "sentence", "quotation":
		return tableQuote
	}
	if slices.Contains(tableKinds, k) {
		return k
	}
	return ""
}

// limitSaid is a limit as words: "500", "2026-10-01"; "" for none.
func limitSaid(v any) string {
	switch v := v.(type) {
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	case string:
		if s := strings.TrimSpace(v); !tableNothing.MatchString(s) {
			return s
		}
	}
	return ""
}

// limit is a limit as the column's cells have it: "1 kg" is 1000 where they hold grams.
func (c *tableColumn) limit(s string) (x float64, ok bool) {
	unit, scale := columnUnit(c.Unit)
	a := figuresOf(s, unit, pointForm)
	if len(a) == 0 {
		return 0, false
	}
	return a[0].in(unit, scale), true
}

// in is a figure as a column in that unit has it, where it says none of its own it's taken as that.
func (a tableAmount) in(unit tableUnit, scale float64) float64 {
	switch {
	case a.unit.known() && a.unit.of == unit.of:
		return (a.base() - unit.plus) / unit.times / scale
	case a.times > 1:
		return a.full() / scale
	}
	return a.n
}

// asSaid is a limit in the column's own measure. The message's words for it say what it's in: of "over $500 million" 500000000
// is 500 where the column holds millions, and of "higher than 14,000 feet" 14000 is 4267.2 where it holds meters.
func (c *tableColumn) asSaid(limit, asked, message string) string {
	want := figuresOf(limit, tableUnit{}, pointForm)
	if tableKind(c) != tableNumber || len(want) == 0 || want[0].unit.known() || want[0].times > 1 {
		return limit
	}
	unit, scale := columnUnit(c.Unit)
	for _, words := range []string{asked, message} {
		for _, a := range amountsOf(words, unit) {
			for _, a := range a.reads() {
				if (a.n == want[0].n || a.full() == want[0].n) && (a.unit.known() && a.unit.of == unit.of || a.times > 1) {
					return strconv.FormatFloat(rounded(a.in(unit, scale), 6), 'f', -1, 64)
				}
			}
		}
	}
	return limit
}

// saidIn is whether the message says a limit: the figure itself, also in another unit, or the year of a date.
func (c *tableColumn) saidIn(message, limit string) bool {
	if d := datesIn(limit); tableKind(c) != tableNumber && len(d) > 0 && len(limit) >= 4 && limit[:4] == d[0][:4] {
		return strings.Contains(message, d[0][:4])
	}
	want := figuresOf(limit, tableUnit{}, pointForm)
	if len(want) == 0 {
		return false
	}
	x, _ := c.limit(limit)
	unit, scale := columnUnit(c.Unit)
	for _, a := range amountsOf(message, unit) {
		for _, a := range a.reads() {
			if a.n == want[0].n || a.full() == want[0].full() || math.Abs(x-a.in(unit, scale)) <= .005*math.Abs(x) {
				return true
			}
		}
	}
	return slices.Contains(countsIn(message), int(math.Abs(want[0].full())))
}

// tidy puts a plan into the form everything after goes by. What a program can't use is left out.
func (p *tablePlan) tidy() {
	line := func(s string, n int) string { return shortLine(strings.TrimSpace(s), n) }
	lines := func(all []string, most, n int) (out []string) {
		for _, s := range all {
			if s = line(s, n); s != "" && !slices.Contains(out, s) && len(out) < most {
				out = append(out, s)
			}
		}
		return out
	}
	p.Title = firstOf(line(p.Title, 60), "A table")
	if p.Row = line(rowOfRe.ReplaceAllString(p.withoutColumns(p.Row), ""), 200); p.Row != "" {
		if rowOneRe.MatchString(p.Row) {
			p.Row = "Each row is " + lowerFirstWord(p.Row)
		}
		p.Row = sentence(p.Row)
	}
	counts := countsIn(p.message)
	if len(counts) == 0 { // "now the same for Asia"
		counts = countsIn(p.earlier)
	}
	if n, err := p.Many.Int64(); err == nil && n > 0 && n <= 1000 && slices.Contains(counts, int(n)) {
		p.many = int(n)
	}
	p.One = line(articleRe.ReplaceAllString(strings.TrimSpace(p.One), ""), 40)
	for _, all := range [][]string{p.Belongs, p.Out} { // an example there misleads whoever goes by it
		for i, s := range all {
			all[i] = strings.TrimSpace(exampleRe.ReplaceAllString(namesAsideRe.ReplaceAllString(s, ""), ""))
		}
	}
	p.notToCompare()
	p.eitherSide()
	p.Belongs, p.Out = lines(p.Belongs, 8, 240), lines(p.Out, 8, 240)
	p.Belongs = slices.DeleteFunc(p.Belongs, p.keptOut)
	if p.many > 0 { // that it's among the twelve nobody can say who reads about one
		among := func(s string) bool { return slices.Contains(countsIn(abroadToo.ReplaceAllString(s, " ")), p.many) }
		p.Belongs, p.Out = slices.DeleteFunc(p.Belongs, among), slices.DeleteFunc(p.Out, among)
	}
	for i, s := range p.Lists {
		p.Lists[i] = listOnRe.ReplaceAllString(s, "")
	}
	p.Corners, p.Lists, p.Searches = lines(p.Corners, 6, 100), lines(p.Lists, 5, 100), lines(p.Searches, 5, 120)
	asked := slices.ContainsFunc(p.Columns, func(c *tableColumn) bool { return c != nil && strings.TrimSpace(c.Asked) != "" })
	var cols []*tableColumn
	needed := p.needed()
	for _, c := range p.Columns {
		if c == nil {
			continue
		}
		c.Name = line(c.Name, 40)
		if c.Name == "" || p.ownColumn(c) || asked && strings.TrimSpace(c.Asked) == "" && !needed[squashed(c.Name)] || len(cols) == tableColumnsMost ||
			slices.ContainsFunc(cols, func(o *tableColumn) bool { return squashed(o.Name) == squashed(c.Name) }) {
			continue
		}
		if c.Kind = firstOf(tableKind(c), tableWords); c.Kind == tableOne && len(c.Of) < 2 {
			c.Kind = tableWords
		}
		c.Counts, c.Look, c.Of = line(convertRe.ReplaceAllString(c.Counts, ""), 260), lines(c.Look, 8, 40), lines(c.Of, 20, 40)
		if c.Unit = line(c.Unit, 40); c.Kind != tableNumber {
			c.Unit = ""
		}
		if c.unit, c.scale, c.per = columnMeasure(c.Unit); p.tested(c) {
			c.unit, c.scale, c.per, c.scored, c.tests = tableUnit{}, 1, "", true, c.testNames()
		}
		c.words = map[string]bool{}
		for _, w := range append(slices.Clone(c.Look), c.Name) {
			for _, k := range nameTokens(w) {
				if len(k) > 2 && !docStop[k] {
					c.words[k] = true
				}
			}
		}
		cols = append(cols, c)
	}
	p.Columns = cols
	column := func(name string) int {
		return slices.IndexFunc(cols, func(c *tableColumn) bool { return squashed(c.Name) == squashed(name) && name != "" })
	}
	p.order, p.rank = column(p.Order), column(p.First.Column)
	p.up = p.order < 0 || cols[p.order].Kind != tableNumber
	if p.rank >= 0 && !measuredKind(cols[p.rank].Kind) {
		p.rank = -1
	}
	if p.rank >= 0 { // then that's its order as well
		p.order, p.up = p.rank, strings.EqualFold(strings.TrimSpace(p.First.By), "least")
	}
	p.Limits = slices.DeleteFunc(p.Limits, func(x *tableLimit) bool {
		if x == nil {
			return true
		}
		if x.col = column(x.Column); x.col < 0 || !measuredKind(cols[x.col].Kind) {
			return true
		}
		if s := limitSaid(x.Least); cols[x.col].saidIn(p.asks(), s) {
			x.least = cols[x.col].asSaid(s, x.Asked, p.asks())
		}
		if s := limitSaid(x.Most); cols[x.col].saidIn(p.asks(), s) {
			x.most = cols[x.col].asSaid(s, x.Asked, p.asks())
		}
		return x.least == "" && x.most == ""
	})
	switch p.Subject = strings.TrimSpace(p.Subject); { // also where a model didn't think of it: the message says "AI", and a row is a model
	case tableModelsRe.MatchString(p.message) && (strings.EqualFold(p.Subject, "AI models") || rowModelRe.MatchString(p.Row+" "+p.One)):
		p.Subject = "AI models"
	case strings.EqualFold(p.Subject, "software") && tableSoftware.MatchString(p.message):
		p.Subject = "software"
	default:
		p.Subject = "other"
	}
	p.firms = firmRe.MatchString(p.One)
	p.kind, p.several = map[string]bool{}, map[string]bool{}
	for _, w := range nameTokens(p.One) {
		if docStop[w] {
			continue
		}
		many := w + "s"
		if strings.HasSuffix(w, "y") {
			many = strings.TrimSuffix(w, "y") + "ies"
		}
		p.kind[w], p.kind[many], p.kind[w+"s"], p.several[many] = true, true, true, true
	}
	p.events = p.happen()
}

// withoutColumns is what a row is without what its columns hold: it stands in the block all the while.
func (p *tablePlan) withoutColumns(row string) string {
	for _, by := range []string{", with ", " with ", ", showing ", ", including ", ": "} {
		a, b, ok := strings.Cut(row, by)
		if !ok || len(strings.Fields(a)) < 4 {
			continue
		}
		n, tail := 0, nameTokens(b)
		for _, c := range p.Columns {
			if c != nil && slices.ContainsFunc(nameTokens(c.Name+" "+c.Asked), func(k string) bool {
				return len(k) > 2 && !docStop[k] && slices.ContainsFunc(tail, func(w string) bool { return sameStem(w, k) })
			}) {
				n++
			}
		}
		if n >= 2 {
			return a
		}
	}
	return row
}

// keptOut is whether a sentence lets in what the plan keeps out by name: "a national monument is in unless ..." beside
// "national monuments, historic sites". Of the two the shorter one is what was meant.
func (p *tablePlan) keptOut(says string) bool {
	ws := slices.DeleteFunc(nameTokens(says), func(w string) bool { return w == "also" || w == "a" || w == "an" || w == "the" || w == "any" })
	return slices.ContainsFunc(p.Out, func(out string) bool {
		return slices.ContainsFunc(betweenOwnRe.Split(out, -1), func(one string) bool {
			kind := nameTokens(articleRe.ReplaceAllString(strings.TrimSpace(one), ""))
			if len(kind) == 0 || len(kind) > 4 || len(kind) >= len(ws) {
				return false
			}
			for i, k := range kind {
				if !sameStem(ws[i], k) {
					return false
				}
			}
			return !slices.ContainsFunc(ws[len(kind):], func(w string) bool { return w == "not" || w == "isnt" || w == "arent" || w == "out" || w == "never" })
		})
	})
}

// ownColumn is whether a column only says again what a row is called, or where its page is. The source of a river and the
// website of a museum are something else, where the message asks for them.
func (p *tablePlan) ownColumn(c *tableColumn) bool {
	name := strings.TrimSpace(c.Name)
	if says := c.Counts + " " + strings.Join(c.Look, " "); strings.TrimSpace(c.Asked) != "" && (websiteRe.MatchString(name) || sourceRe.MatchString(name) && (risesRe.MatchString(says) || !ofFiguresRe.MatchString(says))) {
		return false
	}
	return tableOwnColumn.MatchString(name) || squashed(name) == squashed(articleRe.ReplaceAllString(strings.TrimSpace(p.One), "")) && p.One != ""
}

var (
	websiteRe   = regexp.MustCompile(`(?i)^web ?sites?$`)
	sourceRe    = regexp.MustCompile(`(?i)^sources?$`)
	risesRe     = regexp.MustCompile(`(?i)\b(?:rises?|begins?|starts?|springs?|headwaters?|flows?|origin\w*)\b`)
	ofFiguresRe = regexp.MustCompile(`(?i)\b(?:pages?|links?|urls?|web|web ?sites?|cit\w*|references?|figures?|data|facts?|information|numbers?|values?|rows?|table|publications?|articles?|taken|found|looked)\b`) // that's a table's own source
)

// linkHead is what the column with each row's page is called.
func (p *tablePlan) linkHead() string {
	if slices.ContainsFunc(p.Columns, func(c *tableColumn) bool { return sourceRe.MatchString(c.Name) }) {
		return "Page"
	}
	return "Source"
}

// strangeNames are the names a sentence has and the message doesn't: words with a capital that don't begin it, or with one
// in their middle. Initials like U.S. aren't meant, and in German no noun behind an article, a number or how it is, for there
// each has a capital.
func strangeNames(sentence, message string) (out []string) {
	has := " " + plainWords(message) + " "
	words := strings.Fields(sentence)
	nouns := nounsUp(words)
	for i, w := range words {
		if nouns && i > 0 && nounAfterRe.MatchString(words[i-1]) && (i == 1 || !startsUpper(words[i-1])) {
			if r, size := utf8.DecodeRuneInString(w); unicode.IsUpper(r) && !strings.ContainsFunc(w[size:], unicode.IsUpper) {
				continue
			}
		}
		w = strings.TrimFunc(w, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
		w = strings.TrimSuffix(strings.TrimSuffix(w, "'s"), "’s")
		if utf8.RuneCountInString(w) < 3 || strings.ToUpper(w) == w || strings.Contains(w, ".") {
			continue
		}
		up, inner := false, false
		for k, r := range w {
			up, inner = up || k == 0 && unicode.IsUpper(r), inner || k > 0 && unicode.IsUpper(r)
		}
		if !inner && (!up || i == 0) {
			continue
		}
		known := true
		for _, k := range strings.Fields(plainWords(w)) {
			known = known && (strings.Contains(has, " "+k+" ") || slices.ContainsFunc(strings.Fields(has), func(h string) bool { return sameStem(h, k) }))
		}
		if !known && !slices.Contains(out, w) {
			out = append(out, w)
		}
	}
	return out
}

var (
	nounAfterRe   = regexp.MustCompile(`(?i)^(?:der|die|das|den|dem|des|(?:k|m|d|s)?ein(?:e[mnrs]?)?|[\d.,]+|\p{L}{3,}e[mnrs]?)$`)
	nounLangWords = strings.Fields("der das ein eine einen ist und mit von jede jeder jedes wurde sind hat im zum zur")
)

// nounsUp is whether a sentence is German, where every noun has a capital.
func nounsUp(words []string) bool {
	n := 0
	for _, w := range words {
		if slices.Contains(nounLangWords, strings.ToLower(w)) {
			n++
		}
	}
	return n >= 2
}

func startsUpper(s string) bool {
	r, _ := utf8.DecodeRuneInString(s)
	return unicode.IsUpper(r)
}

var countNames = map[string]int{"one": 1, "two": 2, "three": 3, "four": 4, "five": 5, "six": 6, "seven": 7, "eight": 8, "nine": 9, "ten": 10, "eleven": 11, "twelve": 12, "thirteen": 13, "fourteen": 14,
	"fifteen": 15, "sixteen": 16, "seventeen": 17, "eighteen": 18, "nineteen": 19, "twenty": 20, "thirty": 30, "forty": 40, "fifty": 50, "sixty": 60, "seventy": 70, "eighty": 80, "ninety": 90, "hundred": 100, "thousand": 1000}

// countsAbroad is those of a few more languages, for what a message asks for: "die zehn höchsten Berge" had all of them looked up. They
// aren't among countNames, by which sentences are checked: "due" is two in Italian.
var countsAbroad = map[string]int{
	"zwei": 2, "drei": 3, "vier": 4, "fünf": 5, "sechs": 6, "sieben": 7, "acht": 8, "neun": 9, "zehn": 10, "elf": 11, "zwölf": 12, "fünfzehn": 15, "zwanzig": 20, "fünfundzwanzig": 25, "dreißig": 30, "dreissig": 30, "vierzig": 40, "fünfzig": 50, "hundert": 100, "dutzend": 12,
	"deux": 2, "trois": 3, "quatre": 4, "cinq": 5, "sept": 7, "huit": 8, "neuf": 9, "dix": 10, "onze": 11, "douze": 12, "douzaine": 12, "dizaine": 10, "quinze": 15, "vingt": 20, "trente": 30, "quarante": 40, "cinquante": 50, "cent": 100,
	"dos": 2, "tres": 3, "cuatro": 4, "cinco": 5, "seis": 6, "siete": 7, "ocho": 8, "nueve": 9, "diez": 10, "once": 11, "doce": 12, "docena": 12, "quince": 15, "veinte": 20, "veinticinco": 25, "treinta": 30, "cuarenta": 40, "cincuenta": 50, "cien": 100,
	"due": 2, "tre": 3, "quattro": 4, "cinque": 5, "sei": 6, "sette": 7, "otto": 8, "nove": 9, "dieci": 10, "undici": 11, "dodici": 12, "dozzina": 12, "quindici": 15, "venti": 20, "trenta": 30, "quaranta": 40, "cinquanta": 50, "cento": 100,
	"dois": 2, "duas": 2, "três": 3, "quatro": 4, "sete": 7, "oito": 8, "dez": 10, "doze": 12, "dúzia": 12, "vinte": 20, "trinta": 30, "quarenta": 40, "cinquenta": 50, "cem": 100,
	"twee": 2, "drie": 3, "vijf": 5, "zes": 6, "zeven": 7, "negen": 9, "tien": 10, "twaalf": 12, "vijftien": 15, "twintig": 20, "vijfentwintig": 25, "dertig": 30, "veertig": 40, "vijftig": 50, "honderd": 100, "dozijn": 12,
}

// abroadToo is English words that are a number in another language: 100, 11, 2 and 7.
var abroadToo = regexp.MustCompile(`(?i)\b(?:(?:per|pour) cent|once|due|sept)\b`)

// countSaid is the number a word says, 0 for none.
func countSaid(word string) int {
	if n := countNames[word]; n > 0 {
		return n
	}
	return countsAbroad[word]
}

// countsIn is every whole number a message says, in figures or in words: 20, twenty-five, two dozen.
func countsIn(message string) (all []int) {
	f := strings.Fields(plainWords(message))
	for i, w := range f {
		n, err := strconv.Atoi(w)
		if err != nil {
			n = countSaid(w)
		}
		before := 0
		if i > 0 {
			before = countSaid(f[i-1])
			if k, err := strconv.Atoi(f[i-1]); err == nil {
				before = k
			}
		}
		switch {
		case w == "dozen" || w == "dozens":
			n = 12 * max(before, 1)
		case w == "hundred" && before > 0 && before < 10:
			n = 100 * before
		case n > 0 && n < 10 && before >= 20 && before < 100 && err != nil:
			n += before
		}
		if n > 0 {
			all = append(all, n)
		}
	}
	return all
}

// frame is what everybody who looks for its rows is told of a table, with most of the message; frameFor is that with as much
// of it as somebody needs who reads about one thing.
func (p *tablePlan) frame() string { return p.frameFor(tableMessage) }

func (p *tablePlan) frameFor(most int) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Today is %s. Somebody asked for a table:\n<<<\n%s\n>>>\nMany make it together, and a program puts it together. You do one small part of the work, which comes last here, and nothing else: no table, no page.\n%s", time.Now().Format("January 2, 2006"), shortMessage(p.message, most), p.Row)
	if len(p.Belongs) > 0 {
		b.WriteString("\nIt belongs when: " + strings.Join(p.Belongs, "; "))
	}
	if len(p.Out) > 0 {
		b.WriteString("\nIt doesn't: " + strings.Join(p.Out, "; "))
	}
	return b.String()
}

// later is what somebody who reads about one thing is told where only so many go into the table.
func (p *tablePlan) later() string {
	if p.many == 0 {
		return ""
	}
	return fmt.Sprintf(" Only %d go into the table in the end, and that's decided when all have been read: it's no reason to say no here.", p.many)
}

// wanted is which of all there are a table of so many has.
func (p *tablePlan) wanted() string {
	if p.rank < 0 {
		return "the ones that fit the words of the message best, as somebody who knows the subject well would pick them"
	}
	c := p.Columns[p.rank]
	first := map[bool]string{true: "the lowest first", false: "the highest first"}[p.up]
	if c.Kind != tableNumber {
		first = map[bool]string{true: "the earliest first", false: "the latest first"}[p.up]
	}
	return fmt.Sprintf("those that come first of all by this, %s: %s (%s)", first, c.Name, firstOf(c.Counts, c.Name))
}

// told is how a reader is told of a column.
func (c *tableColumn) told(n int) string {
	what := map[string]string{tableWords: "a few words", tableYear: "a year", tableDate: "a day, as much of it as is said", tableYesNo: "yes or no", tableOne: "one of: " + strings.Join(c.Of, ", "),
		tableQuote: "one sentence, copied as it stands"}[c.Kind]
	if c.Kind == tableNumber {
		what = "a number, " + firstOf(c.Unit, "as it stands")
	}
	return fmt.Sprintf("%d. %s (%s): %s", n, c.Name, what, firstOf(c.Counts, c.Name))
}

// withUnit is a value as words have it: 624 feet.
func (c *tableColumn) withUnit(value string) string {
	if c.Unit == "" || strings.Trim(value, "0123456789.,") != "" { // "1 kg" has its own
		return value
	}
	return value + " " + c.Unit
}

// head is a column's heading, with what it's measured in.
func (c *tableColumn) head() string {
	unit := strings.Fields(c.Unit)
	if len(unit) > 1 && sameStem(squashed(unit[0]), squashed(c.Name)) { // Visitors (visitors a year)
		unit = unit[1:]
	}
	if len(unit) == 0 || strings.Contains(squashed(c.Name), squashed(c.Unit)) {
		return c.Name
	}
	return c.Name + " (" + strings.Join(unit, " ") + ")"
}
