package main

// A long task that is a pile (Dec 27 2026, the user's pick after the night in which all five computers worked as a
// swarm): the same job for many things that need nothing from each other, like 96 mails to answer by the same rules or
// 40 texts to translate. As an ordinary long task those mails took 16.6 minutes on Dec 24: a model shared them out over
// six steps, the slowest computer held up the last ones, and at the end one model wrote every answer out again, for six
// minutes. As a pile, dealt out by a program, they took 3.3.
//
// Here is how a request is known for one. A program counts its lists (hydra_pile_lists.go). Only when it finds one with
// enough things, or a number of things asked for, a model gets one short question, with a prompt of its own: which list
// is it, is it the same work for each, and can each be done without the others? What it says is held against the request
// before anything comes of it: a list it names has to be there, and so has every rule it reads out of it. Anything else
// than a clear yes, and the task goes the way every long task goes (onePass), with the same words as before.
//
// Then: the parts and who does them (hydra_pile_parts.go), what comes back (hydra_pile_read.go), and putting it in a row
// (hydra_pile_join.go).

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const (
	pileAskRoom   = 2048            // tokens the model's answer has room for
	pileAskTime   = 3 * time.Minute // nobody waits longer for it
	pileAskLists  = 8               // lists it's shown with a letter
	pileAskFirst  = 3               // things it sees of a long one, beside the last
	pileAskWhole  = 1500            // characters of a list it sees whole
	pileEarlier   = 16_000          // characters of what was said in the chat before
	pileMineMost  = 8000            // of them in one of the person's messages: the rules may stand there
	pileReplyMost = 2500            // and in a reply
	pileToldMost  = 3000            // characters of the request's lines on the fields
	pileNameMost  = 80              // characters of what a thing is called, in a heading
	pileMadeLeast = 1500            // tokens the answers of a made-up list have to come to: fewer are written in one go
)

// Forms the answers of a pile can have.
const (
	pileObjects = "objects" // one list in JSON
	pileTable   = "table"   // a row each, in a table a program writes from objects
	pileCSV     = "csv"     // the same, with commas
	pileText    = "text"    // a text each
	pileCode    = "code"    // all of them in one block of code
)

// TaskPile is what a pile's card says of it (TaskRecord.Pile). The task's steps are its parts.
type TaskPile struct {
	One   string         `json:"one"`  // what one of the things is called: mail
	Many  string         `json:"many"` // and several
	Count int            `json:"count"`
	Done  int            `json:"done"`           // how many have an answer
	Made  bool           `json:"made,omitempty"` // a model wrote the list: the request gave only a number
	Back  []TaskPileBack `json:"back,omitempty"` // what the check sent back
}

// TaskPileBack is an answer the check sent back to its model.
type TaskPileBack struct {
	Step   string `json:"step"`
	Device string `json:"device"`
	What   string `json:"what"`             // what was wrong, in a sentence or two
	Mended bool   `json:"mended,omitempty"` // it isn't any more
	Open   bool   `json:"open,omitempty"`   // the model is at it now
}

// pileThing is one of the things a pile is about.
type pileThing struct {
	n     int        // its number: the person's own, else its place in the list
	id    string     // what it goes by where that isn't its number alone: "A-17", "20b", "Mains 3" (hydra_pile_names.go)
	own   string     // its number or code as it stands in the text, which two may have; "" when it's n
	name  string     // what it's called, "" when it's only a number
	by    string     // what stands in brackets behind its number, mostly who it's from: "Mia Berg"
	under string     // the heading it stands under, where the pile is made of several lists
	over  []pileOver // the headings halfway that it may stand under as well
	text  string
	key   map[string]json.RawMessage // of an object in JSON: what it goes by, which its answer has to have too
	ai    bool                       // a line of it speaks to AI models (speaksToAI)

	tongue string   // the language it's written in, where its answer is held against that (hydra_pile_tongue.go)
	author string   // who it's from, where its text says so (hydra_pile_whose.go)
	names  []string // and the names of that one, where somebody is answered
}

// pile is a request that is one, sized up.
type pile struct {
	title, one, many string
	things           []pileThing
	made             bool   // a model wrote the list
	today            string // the day and the time it was asked at, as the chat's message has it: so does every part
	common           string // the request without its things: what every part gets
	short            int    // characters that were left out in the middle of it, since it's too long for a part
	rest             string // what follows the last of them and may still be a piece of it
	notes            string // what the person keeps for their chats, "" for a long task's (hydra_alike.go)
	head             string // what it takes to read a thing: a table's first lines
	inJSON           bool   // the things are objects in JSON themselves
	asked            string // the request's own words, without its things and what was said before it
	commas           bool   // its amounts have a comma before their cents: 12,50

	// What can be counted otherwise (hydra_pile_beside.go).
	lists      []textList // where the things stand in the request
	beside     []textList // what stands beside them and looks like them
	within     []textList // lines below some of them that may be things as well (textList.within)
	ends       []textItem // the last thing and what follows it by paragraphs, where only whoever reads them can say which are its own
	postscript string     // a P.S. below the last of them, which is read as its own
	took       string     // what's to be said of what was taken: "Not taken: 3 more that look like them"
	held       string     // and of what a model holds for something else: "The 4 from … on were taken for rules."
	// with is the same pile with some of what stands beside it, and its last thing cut there.
	with func(more []textList, end thingEnd) (*pile, string)

	form    string
	answer  string          // what an answer holds, so that several writers write alike
	fields  []pileField     // of an answer, in their order; none for text and code
	shown   bool            // the request itself has an example of one
	told    string          // the lines of the request that say what its fields are
	number  string          // the field with a thing's number; "" when the answers' form has none (pileMark takes its place)
	wrap    string          // the field the list stands in, when the request wants it in one
	rules   []pileRule      // what can be tested on an answer
	spoken  map[string]bool // the languages the request names beside that, for Tongue
	theirs  map[string]bool // and those that the person uses or has named, for Stray
	near    map[string]bool // others that stand near: in the things, earlier in the chat
	words   int             // about how long one is
	hard    bool            // it has to be worked out
	also    string          // what's wanted about all of them together
	first   bool            // and it stands before them
	tagged  bool            // the things' texts don't say their numbers, so a part's are written before them
	called  bool            // their numbers come with what they are: "Mail 17", not "17."
	byPlace bool            // their numbers are only their places: the person's list has none
	each    float64         // parts for each computer, when it's more than pilePartsEach

	ids map[string]bool // what those go by that have more than a number (hydra_pile_names.go)

	said []saying // the request's own sentences, each with what it's about (hydra_pile_rules.go)

	named   bool     // the names of some that the things are from are known (hydra_pile_whose.go)
	numbers struct { // and of which kind the numbers they give are, and how they're made, for Number
		kind   int
		made   string
		marked bool // a # will do, without the word for it
	}
}

// tells is what whoever does something of it is told first, with the person's notes behind it, as in a chat.
func (p *pile) tells(words string) string {
	if p.notes == "" {
		return words
	}
	return words + "\n\n" + p.notes
}

// pileField is a field of an answer.
type pileField struct {
	name string
	kind string          // "number", "words", "yes" or "", as the request's own example shows it
	like json.RawMessage // and what that example holds there
	// What the request lets it be (saidOf): it may be missing, or empty, and it's null or 0 when there's nothing to say.
	missing, empty, null, zero bool
}

// pileRule is a rule of the request that a program can test on an answer without knowing the right one.
type pileRule struct {
	Field  string
	OneOf  []string
	Most   int
	nearly bool // the request says "80 words" and not "at most"
	Has    string
	Names  string
	Tongue bool   // an answer is in its thing's own language (hydra_pile_tongue.go)
	Stray  bool   // it hasn't strayed into one that nobody uses or asked for (chatTongues)
	Number string // it names the number its thing gives, which the request calls so: "order number" (hydra_pile_whose.go)
}

// pileMark is the field that holds a thing's number where the answers' own form has none: a program takes it out again.
const pileMark = "#"

// ---------- the question ----------

// pileSays is what the model says of a request.
type pileSays struct {
	Why, List, After, Title, One, Many, Answer, Form, Also, Where string
	Pile, Hard                                                    bool
	First, Words                                                  int
	Fields                                                        []string
	Rules                                                         []pileRule
}

// middleOut is a text without its middle, when it's longer than head and tail together.
func middleOut(s string, head, tail int) string {
	r := []rune(s)
	if len(r) <= head+tail+100 {
		return s
	}
	return string(r[:head]) + fmt.Sprintf("\n[… %d characters left out …]\n", len(r)-head-tail) + string(r[len(r)-tail:])
}

// pileOutline is the request as the model sees it that sizes it up: every word of it but for the long lists, of which
// it sees the first things and the last. The last one is the longest, since what's meant for all may stand at its end.
func pileOutline(goal string, lists []textList) string {
	return pileOutlineOf(goal, lists, pileAskWhole)
}

// pileOutlineOf is it with lists of up to so many characters whole.
func pileOutlineOf(goal string, lists []textList, most int) string {
	var b strings.Builder
	at := 0
	for i, l := range lists {
		b.WriteString(middleOut(goal[at:l.from()], 4000, 2000))
		fmt.Fprintf(&b, "\n<<< List %c: %d things >>>\n", 'A'+i, len(l.Items))
		whole, last := l.to()-l.from() <= most, len(l.Items)-1
		for k, it := range l.Items {
			switch text := strings.TrimSpace(goal[it.From:it.To]); {
			case k == last:
				fmt.Fprintf(&b, "[%d] %s\n", k+1, middleOut(text, 500, 700))
			case whole || k < pileAskFirst:
				fmt.Fprintf(&b, "[%d] %s\n", k+1, middleOut(text, 400, 100))
			case k == pileAskFirst:
				fmt.Fprintf(&b, "[… %d more like these …]\n", last-pileAskFirst)
			}
		}
		fmt.Fprintf(&b, "<<< end of list %c >>>\n", 'A'+i)
		at = l.to()
	}
	b.WriteString(middleOut(goal[at:], 4000, 2000))
	return b.String()
}

// earlierWords is what was said in the chat before the request, up to six messages of it. Every part gets it too, not only
// the question: nobody else tells the one who does it what "by the rules above" are. So there's more room for what the
// person wrote than a plan's model has (contextBlock).
func earlierWords(history []ChatMessage) string {
	var said []string
	for i, left := len(history)-1, pileEarlier; i >= 0 && len(said) < 6 && left > 0; i-- {
		m, most := history[i], pileReplyMost
		if m.Role == "user" {
			most = pileMineMost
		}
		most = min(most, left)
		text := middleOut(m.Content, most*2/3, most/3)
		left -= utf8.RuneCountInString(text)
		said = append(said, fmt.Sprintf("\n[%s]\n%s\n", m.Role, text))
	}
	if len(said) == 0 {
		return ""
	}
	slices.Reverse(said)
	return "Earlier in this chat (for context only):\n" + strings.Join(said, "") + "\n---\nThe task:\n"
}

// before is what was said in the chat before the request, as the question and every part have it.
func (req taskReq) before() string {
	if req.earlier != "" {
		return req.earlier
	}
	return earlierWords(req.history)
}

// pileQuestion asks whether a request is a pile. It asks for a window as big as the parts will need, so that a model of
// Ollama's isn't loaded twice.
func pileQuestion(req taskReq, lists []textList, asked string) submitReq {
	return pileQuestionOf(req, lists, asked, pileOutline(req.Goal, lists))
}

func pileQuestionOf(req taskReq, lists []textList, asked, outline string) submitReq {
	outline = onlyItsWords(outline)
	counted := make([]string, 0, len(lists)+1)
	longest, rest := 0, req.Goal
	for i, l := range lists {
		counted = append(counted, fmt.Sprintf("List %c has %d things.", 'A'+i, len(l.Items)))
		if n := l.to() - l.from(); n > longest {
			longest, rest = n, req.Goal[:l.from()]+req.Goal[l.to():]
		}
	}
	if asked != "" {
		counted = append(counted, "The request asks for "+asked+". If each of them is a thing of its own that has to be made up, a list of what each one will be is written first and everybody gets it, so no two come out alike: that they have to differ is no reason for no.")
	}
	earlier := req.before()
	msgs := []ChatMessage{{Role: "system", Content: pilePrompt},
		{Role: "user", Content: earlier + outline + "\n\n---\n" + strings.Join(counted, " ") + pileAskEnd}}
	need := max(chatTokens(msgs)+pileAskRoom, tokensIn(earlier+rest)-64+pilePartRoom+taskThinkRoom)
	return submitReq{Private: req.Private, Messages: msgs, Prefer: "part", Think: "off", TaskWork: true, NeedCtx: need,
		Options: map[string]any{"num_predict": pileAskRoom, "temperature": 0}, Purpose: "Hydra: is it a pile?"} // the same request gets the same answer
}

// commaRe is a comma before the end of a list or an object, which models write and JSON doesn't have.
var commaRe = regexp.MustCompile(`,\s*([}\]])`)

// fieldsRead is the fields of the object in a model's reply, as far as it's JSON: what comes after a slip is left out.
func fieldsRead(reply string) map[string]json.RawMessage {
	out := map[string]json.RawMessage{}
	at := strings.IndexByte(reply, '{')
	if at < 0 {
		return out
	}
	dec := json.NewDecoder(strings.NewReader(commaRe.ReplaceAllString(reply[at:], "$1")))
	_, _ = dec.Token()
	for dec.More() {
		k, err := dec.Token()
		var v json.RawMessage
		if err != nil || dec.Decode(&v) != nil {
			break
		}
		if name, ok := k.(string); ok {
			out[name] = v
		}
	}
	return out
}

// readPileSays reads the model's answer, field by field: one it wrote in another way than asked costs only itself.
func readPileSays(reply string) (s pileSays, ok bool) {
	raw := fieldsRead(reply)
	words := func(k string) string {
		var t flexText
		if json.Unmarshal(raw[k], &t) != nil {
			return ""
		}
		return strings.TrimSpace(string(t))
	}
	number := func(k string) int {
		var n flexInt
		_ = json.Unmarshal(raw[k], &n)
		return int(n)
	}
	var is, hard flexBool
	if raw["pile"] == nil || json.Unmarshal(raw["pile"], &is) != nil {
		return s, false
	}
	_ = json.Unmarshal(raw["hard"], &hard)
	s = pileSays{Why: words("why"), List: words("list"), After: words("after"), Title: words("title"), One: words("one"), Many: words("many"), Answer: words("answer"),
		Form: strings.ToLower(words("form")), Also: words("also"), Where: strings.ToLower(words("where")), Pile: bool(is), Hard: bool(hard), First: number("first"), Words: number("words")}
	var fields flexNames
	_ = json.Unmarshal(raw["fields"], &fields)
	s.Fields = fields
	var rules []map[string]json.RawMessage
	_ = json.Unmarshal(raw["checks"], &rules)
	for _, r := range rules {
		var field, has, names flexText
		var most flexInt
		var oneOf flexNames
		_, _, _ = json.Unmarshal(r["field"], &field), json.Unmarshal(r["has"], &has), json.Unmarshal(r["names"], &names)
		_, _ = json.Unmarshal(r["most_words"], &most), json.Unmarshal(r["one_of"], &oneOf)
		s.Rules = append(s.Rules, pileRule{Field: strings.TrimSpace(string(field)), OneOf: oneOf, Most: int(most), Has: strings.TrimSpace(string(has)), Names: strings.TrimSpace(string(names))})
	}
	return s, true
}

// longestLists is the lists that the question shows: of many the longest ones, in their places.
func longestLists(lists []textList) []textList {
	if len(lists) <= pileAskLists {
		return lists
	}
	most := slices.SortedFunc(slices.Values(lists), func(a, b textList) int { return (b.to() - b.from()) - (a.to() - a.from()) })[:pileAskLists]
	return slices.DeleteFunc(slices.Clone(lists), func(l textList) bool {
		return !slices.ContainsFunc(most, func(m textList) bool { return sameList(m, l) })
	})
}

// sizeUp asks whether a request is a pile, and gives it cut and ready when it's one; else why it isn't.
func (t *TaskManager) sizeUp(ctx context.Context, run *taskRun, req taskReq, lists []textList, n int, asked string) (*pile, string) {
	ctx, stop := context.WithTimeout(ctx, pileAskTime)
	defer stop()
	lists = longestLists(lists)
	q := t.bySize(pileQuestion(req, lists, asked))
	p, why, err := pileOf(req, lists, n, asked, q, func(q submitReq) (string, error) {
		text, ev := t.planText(ctx, run, q)
		if ev.Type != "done" {
			return "", errors.New(firstOf(ev.Error, "the question was called off"))
		}
		return text, nil
	})
	if err != nil {
		return nil, err.Error()
	}
	if p == nil || !p.made {
		return p, why
	}
	if p.perThing()*n < pileMadeLeast {
		return nil, "it's so little that one model writes it in one go"
	}
	list := q
	list.Purpose = "Hydra: the list of a pile"
	list.Messages = []ChatMessage{{Role: "system", Content: fmt.Sprintf(pileListPrompt, n, p.many, n, n)}, {Role: "user", Content: p.common + fmt.Sprintf(pileListEnd, n, n)}}
	list.Options = map[string]any{"num_predict": max(pileAskRoom, 80*n)}
	list.NeedCtx = max(q.NeedCtx, chatTokens(list.Messages)+max(pileAskRoom, 80*n))
	for try := 0; try < 2 && ctx.Err() == nil; try++ {
		text, ev := t.planText(ctx, run, list)
		if ev.Type != "done" {
			return nil, firstOf(ev.Error, "the list was called off")
		}
		if p.takeList(text, n) {
			return p, ""
		}
	}
	return nil, fmt.Sprintf("the list of %d %s didn't come out", n, p.many)
}

// pileOf puts the question q with ask, and gives the pile that comes of the answer, or why it's none. An answer nobody can
// read is asked for once more. So is a no to things that are to be made up when all that's against them is that they have
// to differ: the list that's written first sees to that (Dec 27 2026: "24 shops, no two may sell the same thing" was a no
// for it, and took a quarter of an hour the usual way, to come out cut off).
func pileOf(req taskReq, lists []textList, n int, asked string, q submitReq, ask func(q submitReq) (string, error)) (p *pile, why string, err error) {
	earlier := req.before()
	var text string
	var says pileSays
	ok, steady := false, q.Options
	for try := 0; try < 2 && !ok; try++ {
		if text, err = ask(q); err != nil {
			return nil, "", err
		}
		says, ok = readPileSays(text)
		q.Options = map[string]any{"num_predict": pileAskRoom} // asked the same way, it would say the same again
	}
	if !ok {
		return nil, "the model's answer couldn't be read", nil
	}
	if p, why = newPile(earlier, req.Goal, lists, n, says); says.Pile || asked == "" || len(lists) > 0 || !mustDifferRe.MatchString(says.Why) {
		return p, why, nil
	}
	q.Messages = append(slices.Clone(q.Messages), ChatMessage{Role: "assistant", Content: text}, ChatMessage{Role: "user", Content: fmt.Sprintf(pileAskAgain, asked)})
	q.Options, q.NeedCtx = steady, max(q.NeedCtx, chatTokens(q.Messages)+pileAskRoom)
	if text, err = ask(q); err != nil {
		return nil, "", err
	}
	if says, ok = readPileSays(text); ok {
		p, why = newPile(earlier, req.Goal, lists, n, says)
	}
	return p, why, nil
}

// mustDifferRe finds in a model's reason that things have to differ from each other.
var mustDifferRe = regexp.MustCompile(`(?i)\bdiffer|\buniqu|\bno two\b|\balike\b|\brepeat|\brepetiti|\bduplicat|\boverlap|\bdistinct|\bvar(?:y|ied|iety|ies)\b|\bdivers|\bverschieden|\bunterscheid|\bwiederhol|\bdoppelt`)

// bySize has the question go to this computer's own model when the network has only much smaller ones (Prefer
// "largest"): the parts are another matter, but on this one answer the whole task hangs.
func (t *TaskManager) bySize(q submitReq) submitReq {
	own, ok := t.app.ownModel(q.NeedCtx+taskThinkRoom, nil)
	if !ok || !t.app.config().Joined() {
		return q
	}
	for _, m := range append(t.app.node.othersModels(), t.app.node.lentModels()...) {
		if m.ForChat() && autoPick(m) && m.CtxMax >= q.NeedCtx && 2*m.ParamsB > own.ParamsB {
			return q
		}
	}
	q.Prefer = "largest"
	return q
}

// ---------- what comes of the answer ----------

// newPile makes a pile of what the model said, as far as the request bears it out, and what was said in the chat before it
// (earlier); else it says why not. asked is the number of things the request asks to be made up.
func newPile(earlier, goal string, lists []textList, asked int, says pileSays) (*pile, string) {
	if !says.Pile {
		return nil, firstOf(says.Why, "the model says so")
	}
	one, at, made := pileWord(says.One, "thing"), 0, false
	if at, made = says.which(len(lists)); made { // but one of the request's lists has just as many, or it names no number: then that's what they are about
		if k := slices.IndexFunc(lists, func(l textList) bool { return len(l.Items) == asked || asked < pileLeast && len(lists) == 1 }); k >= 0 {
			at, made = k, false
		}
	}
	if !made && (at < 0 || !lists[at].callsThem(one)) { // "mails", and it named the rules: the things called so are meant
		if k := slices.IndexFunc(lists, func(l textList) bool { return l.callsThem(one) }); k >= 0 {
			at = k
		}
	}
	switch {
	case made && asked < pileLeast:
		if same := manyAlike(lists); len(same) > 1 { // nothing is to be made up, so its things stand on several of them: the starters and the mains
			return pileFrom(earlier, goal, same, says, thingEnd{})
		}
		return nil, "the request names no number of things to make up"
	case made:
		return pileFrom(earlier, goal, nil, says, thingEnd{}) // its things come with the list (takeList)
	case at < 0:
		return nil, "it named no list of the request"
	}
	taken := []textList{lists[at]}
	if several := says.several(lists); len(several) > 1 && slices.ContainsFunc(several, func(l textList) bool { return sameList(l, lists[at]) }) {
		taken = several
	}
	return pileFrom(earlier, goal, taken, says, thingEnd{})
}

// pileFrom is the pile of the lists that were taken, or of things that are to be made up when there's none. end is where the last
// thing ends, when a model has said so (alikeEnds).
func pileFrom(earlier, goal string, taken []textList, says pileSays, end thingEnd) (*pile, string) {
	p := &pile{one: pileWord(says.One, "thing"), many: pileWord(says.Many, "things"), answer: says.Answer, form: says.Form, words: clampInt(says.Words, 1, 4000), hard: says.Hard,
		first: says.Where == "before", made: len(taken) == 0, lists: taken}
	if says.Words <= 0 {
		p.words = 80 // it didn't say
	}
	if p.title = strings.TrimSpace(strings.Trim(says.Title, `."`)); p.title == "" || utf8.RuneCountInString(p.title) > 60 {
		p.title = upperFirst(p.many)
	}
	if p.made {
		p.common, p.asked, p.commas = earlier+goal, goal, withCommas(goal)
	} else {
		if slices.ContainsFunc(taken, func(l textList) bool { return !l.alike(taken[0]) && !l.nearly(taken[0]) }) {
			return nil, "its things stand in lists of different kinds"
		}
		cut, last := slices.Clone(taken), 0
		for k, l := range cut {
			if l.to() > cut[last].to() {
				last = k
			}
		}
		if says.First < 2 && len(cut) == 1 && strings.TrimSpace(earlier+goal[:cut[0].from()]+goal[cut[0].to():]) == "" {
			var why string
			if says.First, says.After, why = cut[0].withOrder(goal, says.After); why != "" {
				return nil, why
			}
		}
		var left []textList
		cut[last], left = cut[last].withoutEnd(goal, says.After)
		cut[0] = cut[0].without(says.First)
		p.takeThings(earlier, goal, together(goal, cut), says.After, end)
		for i := range p.things {
			p.things[i].ai = speaksToAI(p.things[i].text)
		}
		p.beside = slices.DeleteFunc(listsBeside(goal, taken[0]), func(l textList) bool { return slices.ContainsFunc(taken, l.touches) })
		p.beside = slices.SortedFunc(slices.Values(slices.Concat(p.beside, left, p.within)), func(a, b textList) int { return a.from() - b.from() })
		p.took = p.tookWords(goal, p.beside)
		p.with = func(more []textList, end thingEnd) (*pile, string) {
			says := says
			more = slices.DeleteFunc(slices.Clone(more), func(l textList) bool { // the last one of the list is a thing after all
				is := len(left) > 0 && l.from() == left[0].from()
				if is {
					says.After = ""
				}
				return is
			})
			return pileFrom(earlier, goal, append(slices.Clone(taken), more...), says, end)
		}
	}
	if why := p.takeForm(says, p.made || p.byNumbers()); why != "" {
		return nil, why
	}
	p.takeSaid()
	p.also = p.aboutAll(says.Also)
	p.rules, p.told = append(pileRules(says.Rules, p.common, p.fields, p.number), p.sureRules()...), fieldLines(p.common, p.fields)
	return p, ""
}

// severalRe is the letters of several lists: "A and B", "Lists A, B and C".
var severalRe = regexp.MustCompile(`^\W*(?:[Ll]ists? )?([A-H](?:(?:\s*[,&+/]\s*|\s+)(?:(?:and|und|et|y|e) )?[A-H])+)\b`)

// several is the lists a model named, when it's more than one.
func (s pileSays) several(lists []textList) (out []textList) {
	m := severalRe.FindStringSubmatch(s.List)
	if m == nil {
		return nil
	}
	for _, r := range m[1] {
		if k := int(r - 'A'); k >= 0 && k < len(lists) && !slices.ContainsFunc(out, func(l textList) bool { return sameList(l, lists[k]) }) {
			out = append(out, lists[k])
		}
	}
	return out
}

// which is the list the model named, by its place (-1: none that's there), or that the things are to be made up.
func (s pileSays) which(lists int) (at int, made bool) {
	for _, w := range strings.FieldsFunc(s.List, func(r rune) bool { return !unicode.IsLetter(r) }) {
		if strings.EqualFold(w, "new") {
			return -1, true
		}
		if len(w) == 1 && unicode.ToUpper(rune(w[0])) >= 'A' && int(unicode.ToUpper(rune(w[0]))-'A') < lists {
			return int(unicode.ToUpper(rune(w[0])) - 'A'), false
		}
	}
	return -1, lists == 0
}

// callsThem says whether a list's things are called by that word: "Mail 17", and not "Name the mail's order first".
func (l textList) callsThem(one string) bool {
	n := 0
	for _, it := range l.Items {
		if strings.HasPrefix(alikeText(it.Name)+" ", alikeText(one)+" ") {
			n++
		}
	}
	return one != "thing" && 5*n >= 4*len(l.Items)
}

// pileWord is what a thing is called, when it's a word or three.
func pileWord(s, other string) string {
	s = strings.TrimSpace(strings.Trim(s, `."'`))
	if s == "" || utf8.RuneCountInString(s) > 30 || strings.ContainsFunc(s, func(r rune) bool { return !unicode.IsLetter(r) && r != ' ' && r != '-' }) {
		return other
	}
	return s
}

// takeThings cuts a list's things out of the request. after is the first words of what's meant for all at the end of its last
// thing, and end where that ends, when somebody has said so. What nobody can place for sure is given to all of them as just
// that, and never as the request's own words: a mail that says "Everybody gets all of the money back" was read as a rule by
// whoever answered the others.
func (p *pile) takeThings(earlier, goal string, l textList, after string, end thingEnd) {
	items := slices.Clone(l.Items)
	last := &items[len(items)-1]
	whole := endBefore(goal, *last, after)
	aLine := l.lineEach(goal)
	closed, signed, sure := signedOff(goal, items)
	theirs := func(at int) bool { return at >= closed && at < signed } // in a P.S. below that mail's closing
	switch {
	case end.at > last.From && !theirs(end.at):
		last.To = end.at
		if end.unsure {
			p.rest = middleOut(strings.TrimSpace(restOf(goal, *last)), 1000, 500)
		}
	case whole < last.To && !theirs(whole):
		last.To = whole
	case sure: // "Best, Mia", as the others end
		last.To = signed
	case signed > 0: // and below that a P.S., or the mail it answers
		if more := goal[signed:max(signed, last.To)]; !ownVoice(more) || postscriptRe.MatchString(strings.TrimSpace(more)) { // one that signedOff left out may be about the answers
			last.To = signed
		}
		p.ends, p.rest = lastParagraphs(goal, *last), middleOut(strings.TrimSpace(restOf(goal, *last)), 1000, 500)
	case aLine:
		if at := looseLine(goal[last.From:last.To]); at > 0 { // "All of them in French, please.", or one more of them
			p.within = append(p.within, l.lines(goal, last.From+at, last.To))
			p.rest = middleOut(strings.TrimSpace(goal[last.From+at:last.To]), 1000, 500)
			last.To = last.From + at - 1
		}
	default:
		if slices.ContainsFunc(items, func(it textItem) bool { return strings.Contains(goal[it.From:it.To], "\n") }) { // a line of its own ends with it
			p.ends = lastParagraphs(goal, *last)
		}
		if last.More > last.To {
			p.rest = middleOut(strings.TrimSpace(goal[last.To:last.More]), 1000, 500)
		}
	}
	if ps := strings.TrimSpace(goal[closed:signed]); ps != "" && last.To >= signed && !ownVoiceRe.MatchString(ps) {
		p.postscript = shortLine(ps, 90)
	}
	p.head, p.tagged, p.inJSON = l.Head, !l.Numbered, l.Kind == "objects"
	p.sortOut(goal, l, items, aLine)
	ids := make([]string, len(items))
	for k, it := range items {
		th := pileThing{n: it.N, name: it.Name, under: it.Under, text: strings.TrimSpace(goal[it.From:it.To])}
		if !l.Numbered {
			th.n = k + 1
		}
		if ids[k] = it.ID; l.Kind == "labels" && !idHeadRe.MatchString(l.Label) && !strings.EqualFold(l.Label, p.one) {
			ids[k] = "" // "Price: 3" is no number of a thing's
		}
		if _, err := strconv.Atoi(strings.TrimSpace(strings.TrimPrefix(oneWord(strings.ToLower(th.name)), oneWord(strings.ToLower(p.one))))); err == nil { // "E-Mail 17" as well, where a model calls them emails
			p.called = p.called || strings.ContainsFunc(th.name, unicode.IsLetter)
			th.name = "" // "Mail 17" is its number again
		}
		p.things = append(p.things, th)
	}
	var own []string // "Order 4703", where the list only counts them
	if !p.called {
		own = p.ownWord()
	}
	switch {
	case !l.Numbered && l.Kind != "numbers" && p.ownNumbers(ids): // a row's own before any that its words speak of
	case !l.Numbered && l.Kind == "numbers" && items[len(items)-1].In > 0 && (own == nil || !p.ownNumbers(own)): // the numbers begin again under each heading
		p.numbersUnder(items)
	case own != nil && p.ownNumbers(own):
		p.tagged = true
	case !l.Numbered && p.ownNumbers(ids): // one of them is there twice
	case !l.Numbered:
		names := make([]string, len(p.things))
		for k, th := range p.things {
			names[k] = th.name
		}
		if p.byPlace = !p.ownNumbers(p.leadIDs()); !p.byPlace {
			for k := range p.things {
				p.things[k].name = names[k] // "A-17: It broke." says more than its code
			}
		}
	}
	if l.Kind == "numbers" {
		p.nameByText()
		p.nameInBrackets()
	}
	for k, it := range items { // "Mia Berg" says more than the whole of her row
		if it.Title != "" {
			p.things[k].name = it.Title
		}
	}
	p.knowsMarks()
	var b, asked strings.Builder // what every part gets, and the person's own words in it
	says := func(s string) { b.WriteString(s); asked.WriteString(s) }
	says(goal[:items[0].From])
	fmt.Fprintf(&b, "[Here stand the %d %s. Yours are below.]", len(items), p.many)
	var over []pileOver
	for k, it := range items {
		if k+1 == len(items) {
			if p.rest != "" {
				fmt.Fprintf(&b, "\n\n[What follows here may still be a piece of the last %s.]", p.one)
			}
			says(goal[it.To:])
			break
		}
		if it.Next > 0 { // a heading halfway, and what stands under it: it's in the thing before it, and may be meant for those after it
			over = overWith(over, pileOver{after: k, text: strings.TrimSpace(goal[it.Next:items[k+1].From])})
		} else if between := goal[it.To:items[k+1].From]; strings.ContainsFunc(between, func(r rune) bool { return unicode.IsLetter(r) || unicode.IsNumber(r) }) {
			says("\n" + strings.TrimSpace(between) + "\n")
			if it.In != items[k+1].In || l.Kind != "rows" && l.Kind != "lines" && !headsOthers(between) {
				b.WriteString("[… and more of them]")
			} else { // "Tuesday:"
				fmt.Fprintf(&b, "[… and the last %d of them]", len(items)-k-1)
				over = overWith(over, pileOver{after: k, text: strings.TrimSpace(between)})
				if l.Kind == "lines" && l.Head == "" && headsOthers(between) { // or one of them that has a colon
					p.within = append(p.within, l.lines(goal, it.To, items[k+1].From))
				}
			}
		}
		p.things[k+1].over = over
	}
	p.asked, p.commas = asked.String(), withCommas(goal)
	p.named = p.theirNames()
	p.common = earlier + middleOut(b.String(), taskTextMost*2/3, taskTextMost/3)
	p.short = max(0, utf8.RuneCountInString(b.String())-taskTextMost)
	if p.inJSON {
		words := alikeText(saidWords(p.asked))
		for k := range p.things {
			p.things[k].key = ownKey(p.things[k].text, words)
		}
	}
}

// nameByText calls numbered things what they are when each is a few words, "7. Valencia", or has them for its heading. The
// portrait of that town stands under its name then, not under "Town 7".
func (p *pile) nameByText() {
	names := make([]string, len(p.things))
	for k, th := range p.things {
		line, _, more := strings.Cut(th.text, "\n")
		m := pileNumberRe.FindStringSubmatch(line)
		if m == nil || more && m[2] == "" {
			return
		}
		if onlyNoted(m) && namedRe.FindString(m[7]) != m[7] { // "Mail 1 (Mia Berg): Hi, …" is who it's from, and then its own words
			return
		}
		if names[k] = strings.Trim(m[7], " \t*_#-–—:|"); names[k] == "" || utf8.RuneCountInString(names[k]) > pileNameMost {
			return
		}
	}
	for k := range names {
		p.things[k].name = names[k]
	}
}

// nameInBrackets notes what stands in brackets behind the numbers: "Email 1 (Mia Berg): Hi, …".
func (p *pile) nameInBrackets() {
	for k := range p.things {
		th := &p.things[k]
		line, _, _ := strings.Cut(th.text, "\n")
		if m := pileNumberRe.FindStringSubmatch(line); m != nil {
			if in := namedRe.FindStringSubmatch(m[7]); in != nil && utf8.RuneCountInString(in[1]+in[2]) <= pileNameMost {
				if th.by = strings.TrimSpace(in[1] + in[2]); th.name == strings.TrimSpace(strings.TrimSpace(m[4])+" "+m[5]) { // "Mail 1" says nothing beside that, where a model calls them emails
					th.name = ""
				}
			}
		}
	}
}

// ownKey is what an object goes by, as it stands in it: {"id": 107}. A field that's empty is there to be filled in, one that's
// called number or code may be what the job is about, a phone's or a country's, and so is any that the request wants changed
// ("Write the SKUs like ABC-123"): of those the model's word counts.
func ownKey(text, asked string) map[string]json.RawMessage {
	var o map[string]json.RawMessage
	if json.Unmarshal([]byte(text), &o) != nil {
		return nil
	}
	for k, v := range o {
		if !slices.Contains([]string{"id", "key", "sku", "uuid"}, strings.ToLower(k)) || strings.TrimSpace(valueWords(v)) == "" || wantsChanged(asked, strings.ToLower(k)) {
			delete(o, k)
		}
	}
	return o
}

// changedRe finds what a request wants changed: "bring all of the SKUs into …", "the ids should look like …".
var changedRe = regexp.MustCompile(`\b(?:chang(?:e|ing)|convert|bring|correct|fix|repair|(?:re)?format|renumber|clean(?: up)?|normali[sz]e|shorten|(?:re)?write|make|turn|put|translate|update|replace|new) (?:(?:all|each|every|of|the|its|their|these|this|a|an|new|wrong|missing) )*(\p{L}+)\b|\b(\p{L}+) (?:should|must|ha(?:s|ve) to|needs? to) (?:be|look|have|start|begin|become|read)\b`)

func wantsChanged(asked, key string) bool {
	for _, m := range changedRe.FindAllStringSubmatch(asked, -1) {
		if w := m[1] + m[2]; w == key || w == key+"s" {
			return true
		}
	}
	return false
}

// lessOfRe finds that a request takes something off: "Remove the prefix from every sku".
var lessOfRe = regexp.MustCompile(`\b(?:remov(?:e|ing)|strip|drop|delete|cut|take|without|shorten|subtract|minus|ohne|entfern\w*|kürz\w*|streich\w*)\b`)

// another is whether a model has put something else than its own where a thing's id stands: "AC-101" for "101". The number of a place
// in the list or in its reply isn't that, and less of the id, 17 for "K-17", only is where the request takes something off it.
func (p *pile) another(key, wrote, own string, places ...int) bool {
	if wrote == "" || wrote == own || slices.ContainsFunc(places, func(n int) bool { return wrote == strconv.Itoa(n) }) {
		return false
	}
	key = strings.ToLower(key)
	return !strings.Contains(own, wrote) || slices.ContainsFunc(p.said, func(s saying) bool {
		plain := alikeText(s.words)
		return lessOfRe.MatchString(plain) && (containsWord(plain, key) || containsWord(plain, key+"s"))
	})
}

// asWritten is the answers with the ids as their models have written them, where that's the job: "Add AC- to every sku". A model gets
// one wrong now and then, so each thing has its own again by then. When most have another one, that was no slip (Dec 29 2026: sixty
// products came back as they were, and "All 60 products are done").
func (p *pile) asWritten(got map[int]pileAnswer) map[int]pileAnswer {
	there, others := map[string]int{}, map[string]int{}
	for _, a := range got {
		for name := range a.fields {
			there[name]++
		}
		for name := range a.wrote {
			others[name]++
		}
	}
	maps.DeleteFunc(others, func(name string, n int) bool { return n < 2 || 2*n <= there[name] })
	if len(others) == 0 {
		return got
	}
	out := map[int]pileAnswer{}
	for i, a := range got {
		if a.fields != nil {
			a.fields = maps.Clone(a.fields)
			for name := range others {
				if v, ok := a.wrote[name]; ok {
					a.fields[name] = v
				}
			}
			a.text = p.objectText(a.fields)
		}
		out[i] = a
	}
	return out
}

// saidWords is what a request says in words: without its examples in JSON and what stands in blocks of data or code.
func saidWords(s string) string {
	var b strings.Builder
	for _, l := range linesOfText(s) {
		if l.fence == 0 {
			b.WriteString(l.s + "\n")
		}
	}
	return quotedKeyRe.ReplaceAllString(b.String(), " ")
}

// endBefore is where a thing ends when the words after begin what's meant for all of them: at the line they stand at the
// beginning of. A quote that isn't there changes nothing.
func endBefore(goal string, it textItem, after string) int {
	want := strings.Fields(strings.ToLower(after))
	if len(want) == 0 {
		return it.To
	}
	text := goal[it.From:it.To]
	for at := strings.IndexByte(text, '\n'); at >= 0; {
		line, _, _ := strings.Cut(text[at+1:], "\n")
		got := strings.Fields(strings.ToLower(line))
		if len(got) >= len(want) && slices.Equal(got[:len(want)], want) && (len(want) > 2 || len(got) == len(want)) {
			return it.From + len(strings.TrimRight(text[:at], " \t\r\n"))
		}
		next := strings.IndexByte(text[at+1:], '\n')
		if next < 0 {
			break
		}
		at += next + 1
	}
	return it.To
}

// takeList takes the list a model has written of the things to make up: n lines with their numbers. Where it has begun
// anew, the last one is what it meant. All of it goes to every part, so that whoever makes one knows what the others are.
func (p *pile) takeList(text string, n int) bool {
	text = madeLineRe.ReplaceAllString(text, "$1 $2")
	for _, l := range slices.Backward(numberLists(linesOfText(text), n)) {
		if len(l.Items) != n || !l.Numbered || l.Items[0].N != 1 {
			continue
		}
		var all strings.Builder
		p.things = nil
		for k, it := range l.Items {
			line := strings.TrimSpace(strings.TrimLeft(strings.Join(strings.Fields(text[it.From:it.To]), " "), "*#"))
			_, words, _ := strings.Cut(line, " ")
			p.things = append(p.things, pileThing{n: k + 1, name: madeName(words), text: line})
			all.WriteString(line + "\n")
		}
		if slices.ContainsFunc(p.things, func(th pileThing) bool { return th.name == "" }) { // some with a name for a heading and some with a number look like a mistake
			for k := range p.things {
				p.things[k].name = ""
			}
		}
		p.common += fmt.Sprintf("\n\nAll %d %s, so that no two come out alike:\n%s", n, p.many, all.String())
		return true
	}
	return false
}

// madeName is what a line of such a list calls its thing: what stands before the first colon or dash, whichever the model
// has put there. "" when that's no name any more but half the line.
func madeName(line string) string {
	line = strings.ReplaceAll(line, "*", "")
	at := madeNameRe.FindStringIndex(line)
	if at == nil || utf8.RuneCountInString(line[:at[0]]) > pileNameMost {
		return ""
	}
	return strings.TrimSpace(line[:at[0]])
}

var (
	// madeNameRe is what a name ends at: a colon, or a dash with a space on both sides.
	madeNameRe = regexp.MustCompile(`: | [-–—] `)
	// madeLineRe is a line whose number has no space after it, as before a name in Chinese.
	madeLineRe = regexp.MustCompile(`(?m)^(\s*\d{1,3}[.)])([^\s\d.)])`)
)

// ---------- the form of an answer ----------

var (
	pileForms = []string{pileObjects, pileTable, pileCSV, pileText, pileCode}
	// numberFields are what a field with a thing's number is called, beside what the things are called.
	numberFields = []string{"#", "n", "no", "no.", "nr", "nr.", "num", "number", "id", "index", "item", "nummer"}
	jsonAskedRe  = regexp.MustCompile(`(?i)\bjsonl?\b|\byaml\b`)
	csvAskedRe   = regexp.MustCompile(`(?i)\bcsv\b|comma[- ]separated|separated by (?:commas|semicolons)`)
	quotedKeyRe  = regexp.MustCompile(`"([^"\\\n]{1,60})"\s*:`)
)

// takeForm settles the form of the answers. The request's own example in JSON is worth more than what the model says of
// it: its fields, their order and what they hold.
func (p *pile) takeForm(says pileSays, numbered bool) (why string) {
	if !slices.Contains(pileForms, p.form) {
		p.form = pileText
		if len(says.Fields) > 0 {
			p.form = pileObjects
		}
	}
	if p.form == pileCode && len(says.Fields) > 0 && (p.inJSON || jsonAskedRe.MatchString(p.common)) { // JSON is no program
		p.form = pileObjects
	}
	if p.form == pileText || p.form == pileCode {
		return ""
	}
	if p.form == pileObjects && !p.inJSON && !jsonAskedRe.MatchString(p.common) && !strings.Contains(p.common, `{"`) { // nobody wants JSON who doesn't say so
		if p.form = pileTable; csvAskedRe.MatchString(p.common) {
			p.form = pileCSV
		}
	}
	for _, f := range says.Fields {
		if f = strings.TrimSpace(f); f != "" && utf8.RuneCountInString(f) <= 60 && !slices.ContainsFunc(p.fields, func(g pileField) bool { return g.name == f }) && f != pileMark {
			p.fields = append(p.fields, pileField{name: f})
		}
	}
	if p.form == pileObjects {
		fields, wrap, why := exampleObject(p.common, p.fields)
		if why != "" {
			return why
		}
		if len(fields) > 0 {
			p.fields, p.wrap, p.shown = fields, wrap, true
		}
	}
	if len(p.fields) == 0 || len(p.fields) > 40 {
		return "the fields of an answer aren't clear"
	}
	for _, f := range p.fields {
		if numbered && p.itsNumber(f) {
			p.number = f.name
			break
		}
	}
	return ""
}

// itsNumber is whether a field of the answers is for the thing's number, so that the program fills it in. The request has to
// show it, with the number of one of them in its example, {"mail": 1, …}, or the things are called so, "Mail 17". A field that's
// only called "id" or "number" may hold an order's own, 4711, or a phone's: that's the model's to write (Dec 29 2026: forty
// orders came back with 1, 2, 3 for their ids, after a program had sent the right ones back). Or a house's, 7, or how many come: so it
// has to be the example's first field, with the number of the first thing.
func (p *pile) itsNumber(f pileField) bool {
	one := strings.EqualFold(f.name, p.one)
	switch {
	case !one && !slices.Contains(numberFields, strings.ToLower(f.name)):
	case f.kind == "number" && one:
		return p.made || p.hasNumber(f.like) || p.called
	case f.kind == "number":
		return p.made || f.name == p.fields[0].name && saidMark(f.like) == p.label(0)
	case f.kind == "" && p.form == pileObjects:
		return p.made || one && p.called
	}
	return false
}

// exampleObject finds the request's own example of an answer: an object with the fields the model named, or most of
// them. wrap is the field its list stands in, when the example shows it in one; why says that the example holds more
// beside that list, which no program can put together.
func exampleObject(s string, named []pileField) (fields []pileField, wrap, why string) {
	alike := func(keys []string) bool {
		if len(named) == 0 {
			return len(keys) > 1
		}
		n := 0
		for _, f := range named {
			if slices.ContainsFunc(keys, func(k string) bool { return strings.EqualFold(k, f.name) }) {
				n++
			}
		}
		return 2*n >= len(named) && 2*n >= len(keys)
	}
	for at, tries := 0, 0; tries < pileLooks; tries++ {
		i := strings.IndexByte(s[at:], '{')
		if i < 0 {
			return nil, "", ""
		}
		at += i
		end := braceEnd(s[at:])
		if end == 0 {
			at++
			continue
		}
		text := s[at : at+end]
		keys, values := objectKeys(text)
		if len(keys) > 0 && values != nil {
			for _, k := range keys {
				var list []json.RawMessage
				if json.Unmarshal(values[k], &list) != nil || len(list) == 0 || list[0][0] != '{' {
					continue
				}
				inner, iv := objectKeys(string(list[0]))
				if !alike(inner) {
					continue
				}
				if len(keys) > 1 {
					return nil, "", "the result holds more than the list of answers"
				}
				return fieldsOf(inner, iv), k, ""
			}
		}
		if values == nil { // an example with words for what goes there: {"mail": <number>, …}
			for _, m := range quotedKeyRe.FindAllStringSubmatch(text, 60) {
				if !slices.Contains(keys, m[1]) {
					keys = append(keys, m[1])
				}
			}
		}
		if alike(keys) {
			return fieldsOf(keys, values), "", ""
		}
		at++
	}
	return nil, "", ""
}

// fieldsOf is an object's fields, each with what it holds.
func fieldsOf(keys []string, values map[string]json.RawMessage) (out []pileField) {
	for _, k := range keys {
		f := pileField{name: k}
		var v any
		if json.Unmarshal(values[k], &v) == nil {
			f.like = values[k]
			switch v.(type) {
			case float64:
				f.kind = "number"
			case string:
				f.kind = "words"
			case bool:
				f.kind = "yes"
			}
		}
		out = append(out, f)
	}
	return out
}

// fieldLines is the lines of a request that say what the fields of an answer are, like - "credit": the store credit; 0 when
// none. They're repeated at the end of every part (pileFormAsk): in three parts of 96 mails, where a store credit was the
// exception, eight of 72 answers promised it in the reply and had a 0 in its field while those lines stood 14,000
// characters before, one with them at the end, and 68 were right instead of 63, for a sixth more time (Dec 27 2026).
// Lines like that stand together; of several places it's the one with the most fields, two at least.
func fieldLines(common string, fields []pileField) string {
	var here, most []string
	n, best := 0, 1
	end := func() {
		if n > best {
			best, most = n, here
		}
		here, n = nil, 0
	}
	for _, l := range linesOfText(common) {
		line := strings.TrimSpace(l.s)
		m := fieldLineRe.FindStringSubmatch(line)
		switch {
		case line == "":
		case m != nil && slices.ContainsFunc(fields, func(f pileField) bool { return strings.EqualFold(f.name, m[1]) }) && !json.Valid([]byte("{"+strings.TrimSuffix(line, ",")+"}")): // nor a piece of an example
			here = append(here, line)
			n++
		case n > 0 && strings.HasPrefix(l.s, " "): // the line before goes on
			here = append(here, line)
		default:
			end()
		}
	}
	end()
	if s := strings.Join(most, "\n"); len(s) <= pileToldMost {
		return s
	}
	return ""
}

// fieldLineRe is a line that begins with a field's name and a colon, whatever marks stand around it.
var fieldLineRe = regexp.MustCompile("^(?:[-*•·] +|\\d{1,2}[.)] +)?[\"'`*_“„]*([^\"'`*_“”„:|]{1,60}?)[\"'`*_”“]* ?[:=] ?\\S")

// objectKeys is an object's keys in their order, with what they hold; nil values when it isn't JSON.
func objectKeys(s string) (keys []string, values map[string]json.RawMessage) {
	if json.Unmarshal([]byte(s), &values) != nil {
		return nil, nil
	}
	dec := json.NewDecoder(strings.NewReader(s))
	_, _ = dec.Token()
	for dec.More() {
		k, err := dec.Token()
		if err != nil {
			break
		}
		if name, ok := k.(string); ok && !slices.Contains(keys, name) {
			keys = append(keys, name)
		}
		var skip json.RawMessage
		if dec.Decode(&skip) != nil {
			break
		}
	}
	return keys, values
}

// braceEnd is where the object ends that s begins with, 0 when it doesn't. Braces in its strings don't count.
func braceEnd(s string) int {
	depth, in := 0, false
	for i := 0; i < len(s); i++ {
		switch c := s[i]; {
		case in && c == '\\':
			i++
		case c == '"':
			in = !in
		case in:
		case c == '{':
			depth++
		case c == '}':
			if depth--; depth == 0 {
				return i + 1
			}
		}
	}
	return 0
}

// ---------- the rules ----------

// pileRules is those of the model's rules that the request bears out: each value, number and word of them stands in it.
// A made-up rule would send good answers back.
func pileRules(rules []pileRule, common string, fields []pileField, number string) (out []pileRule) {
	plain := alikeText(common)
	has := func(s string) bool { return s != "" && containsWord(plain, alikeText(s)) }
	kind := map[string]string{}
	field := func(name string) (string, bool) {
		if len(fields) == 0 {
			return "", true // a text: it's about all of it
		}
		for _, f := range fields {
			if strings.EqualFold(f.name, name) {
				kind[f.name] = f.kind
				return f.name, true
			}
		}
		return "", false
	}
	aText := func(name string) bool { return kind[name] == "" || kind[name] == "words" }
	for _, r := range rules {
		name, ok := field(r.Field)
		if !ok || len(out) == 8 {
			continue
		}
		one := pileRule{Field: name}
		limit, outright := saysWords(plain, r.Most)
		switch {
		case len(r.OneOf) > 1 && len(r.OneOf) <= 40 && len(fields) > 0 && !slices.ContainsFunc(r.OneOf, func(v string) bool { return !has(v) }):
			one.OneOf = r.OneOf
		case r.Most > 2 && r.Most <= 5000 && aText(name) && limit:
			one.Most, one.nearly = r.Most, !outright
		case utf8.RuneCountInString(r.Has) > 1 && utf8.RuneCountInString(r.Has) <= 80 && aText(name) && has(r.Has):
			one.Has = r.Has
		case r.Names != "" && len(fields) > 0 && aText(name):
			other, ok := field(r.Names)
			if !ok || other == name || other == number { // its number is ours, not its customer's
				continue
			}
			one.Names = other
		default:
			continue
		}
		out = append(out, one)
	}
	return out
}

// wordLimitRe is a number, or a word for one, with a word for words behind it, in the languages people are likely to write in.
var wordLimitRe = regexp.MustCompile(`([0-9]+|[a-z]+(?:-[a-z]+)?)(?:-| )(?:words?|wörtern?|worte?n?|mots?|palabras?|parole?|palavras?|woorden|ord|słów)(?:[^\p{L}]|$)`)

// numberSaid is a number as a word, "" for one that isn't said in a word or two here.
func numberSaid(n int) string {
	for w, k := range countWords {
		if k == n && !strings.Contains(w, " ") {
			return w
		}
	}
	return ""
}

// alikeText is a text without what two ways to write the same differ in: case, spaces, and the kinds of quotes and dashes.
func alikeText(s string) string {
	return strings.Join(strings.Fields(alikeMarks.Replace(strings.ToLower(s))), " ")
}

var alikeMarks = strings.NewReplacer("’", "'", "‘", "'", "`", "'", "“", `"`, "”", `"`, "„", `"`, "«", `"`, "»", `"`, "–", "-", "—", "-", "‑", "-", "\u00a0", " ", "*", "")

// containsWord says whether word stands in s by itself, not as a piece of a longer word or number.
func containsWord(s, word string) bool {
	joins := func(a, b rune) bool {
		return (unicode.IsLetter(a) || unicode.IsNumber(a)) && (unicode.IsLetter(b) || unicode.IsNumber(b))
	}
	first, _ := utf8.DecodeRuneInString(word)
	last, _ := utf8.DecodeLastRuneInString(word)
	for at := 0; word != ""; {
		i := strings.Index(s[at:], word)
		if i < 0 {
			return false
		}
		before, _ := utf8.DecodeLastRuneInString(s[:at+i])
		after, _ := utf8.DecodeRuneInString(s[at+i+len(word):])
		if !(at+i > 0 && joins(before, first)) && !(at+i+len(word) < len(s) && joins(last, after)) {
			return true
		}
		at += i + 1
	}
	return false
}

// ---------- the task ----------

// pile does the task when its request is one, and says whether it was: else nothing has been done yet, and it goes the
// way of every long task.
func (t *TaskManager) pile(ctx context.Context, run *taskRun, req taskReq) bool {
	req.Goal = rowsOnLines(req.Goal) // for the pile alone: when it's none, the task goes on with the request as it came
	lists := listsIn(req.Goal)
	n, asked := countAsked(req.Goal)
	if len(lists) == 0 && n == 0 {
		return false // nobody is even asked
	}
	run.push(true)
	p, why := t.sizeUp(ctx, run, req, lists, n, asked)
	if p == nil {
		if ctx.Err() == nil {
			log.Printf("hydra: task %s is no pile: %s", run.id, why)
		}
		return false
	}
	log.Printf("hydra: task %s is a pile of %d %s", run.id, len(p.things), p.many)
	t.runPile(ctx, run, req, p)
	return true
}
