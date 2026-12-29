package main

// What a small model leaves undone in a chat that works in an open program (programs_chat.go), for the models in Ollama;
// what else they get wrong is in ollama_slips.go, which asks here. Such a model writes the script into its answer and tells
// the person how to run it, says that it can't work in other programs, or says that it's built when it only looked, or when
// the script broke. A line tells it the call to make then.
//
// That line is an order, and a small model does what it says. In a chat whose person has allowed all of its scripts one runs
// at once, and it can change what they have open or delete files. So the line comes only when the message plainly asks for
// something to be made, changed or looked at there. A plan, a list, an opinion or a sum is rightly answered in words; files,
// other apps and the web aren't such a chat's at all; and a model that says it can't, or that it didn't, may well be right.
// English only, and where there's doubt nothing was asked for, as in ollama_asked.go: that's a nudge less, and the other way
// round it's the person's own work. On 70 messages they hadn't seen (Dec 29 2026) these rules took 20 of the 25 that asked
// for something to be made for that, 3 more for perhaps that, and none of the other 45.

import (
	"regexp"
	"slices"
	"strings"
)

// ---------- what a message asks for there ----------

// thereAsk is what a message asks of an open program.
type thereAsk struct {
	here   bool // it may be about something there: not about files, other apps or the web, nor about how something is done
	makes  bool // something is to be made or changed, by the words it begins with
	sure   bool // and for sure: it's a thing there is in such a program ("move the lamp", not "move the meeting")
	looks  bool // something is to be looked at
	throws bool // something is to go
	words  bool // it asks for words as well
}

const (
	// thereOne is how a thing there is spoken of after its verb: "make the …", "move them", "add four …".
	thereOne = `(?:(?:me|us) )?(?:the|an?|my|our|its|his|her|their|this|that|these|those|it|them|each|every|all|both|some|more|another|one|two|three|four|five|six|seven|eight|nine|ten|twelve|\d+|everything|something|what(?:'s| is))\b`
	// thereDo is what can be done with it, and thereNew what's also done with things nobody has counted ("add chairs").
	thereDo = `(?:adjust|align|animate|apply|arrange|assign|attach|bevel|brighten|bring|cent(?:er|re)|change|clear|colou?r|copy|correct|cut|darken|design|dim|duplicate|edit|enlarge|erase|extend|extrude|fill|fix|flip|` +
		`generate|give|group|hang|hide|increase|join|lay|lift|light|lower|make|merge|mirror|model|move|paint|raise|recolou?r|reduce|rename|render|replace|resize|rotate|scale|sculpt|set|shade|shift|shorten|shrink|smooth|split|` +
		`stack|stretch|subdivide|swap|texture|tidy|tilt|trim|turn|update|widen)`
	thereNew  = `(?:add|build|create|decorate|delete|furnish|insert|place|put|remove)`
	thereSee  = `(?:check|count|describe|examine|go|have|inspect|list|look|show|take)`
	thereBare = `(?:` + thereNew + `|` + thereDo + `|` + thereSee + `|clean|get)`
	// thereWritten is what comes in words, whatever verb stands before it: "make a plan", "create a list of furniture".
	thereWritten = `(?:` + thereKept + `|suggestions?|recommendations?|proposals?|ideas?|options?|opinions?|estimates?|calculations?|sums?|maths?|numbers|totals?|averages?|questions?|` +
		`poems?|jokes?|songs?|lyrics|pages?|apps?|games?|timelines?|decisions?|guess(?:es)?|choices?|steps|rules?|spelling|grammar|wording|drafts?|concepts?|designs?|layouts?|charts?|diagrams?|prompts?|briefs?|tutorials?|guides?|` +
		`instructions?|strateg(?:y|ies)|analys[ei]s|reviews?|feedback|names?|titles?|captions?)`
	// and thereKept of those what something can be put into, or taken out of: "add eggs to my list".
	thereKept = `(?:plans?|outlines?|(?:check)?lists?|overviews?|comparisons?|explanations?|summar(?:y|ies)|descriptions?|answers?|repl(?:y|ies)|texts?|notes?|stor(?:y|ies)|letters?|messages?|reports?|schedules?|budgets?|recipes?|menus?|words?|sentences?|paragraphs?)`
	thereSeen = `(?:images?|pictures?|photos?|drawings?|sketch(?:es)?|illustrations?)`
)

var (
	thereAsks = askWay{begin: regexp.MustCompile(`^` + thereBare + `\b`),
		next: regexp.MustCompile(`(?:,\s*(?:and then |and |then |but )?|;\s*|\s(?:and then|and|then|but|&) )(?:please |also |just |now )*(` + thereBare + `)\b`),
		// held: nothing is to be done there, or not yet: "make a plan first". "Don't add a ceiling" holds nothing back.
		held: regexp.MustCompile(`\b(?:(?:don'?t|do not|never|without|not) (?:[\w']+ ){0,3}?(?:anything|(?:the|my|this) scene|yet|now|until|before)\b|nothing (?:yet|for now)\b|before (?:you|we|i|building|making|changing|starting|doing)\b|` +
			`first (?:tell|show|say|describe|explain|list|write|give|let|ask)\b|` + thereWritten + ` first\b|first (?:an?|the|your) (?:[\w'-]+ )?` + thereWritten + `\b|(?:tell|show|ask|describe|explain)(?: \w+){1,3} first\b|(?:hold on|wait|pretend|imagine|suppose|hypothetical(?:ly)?|what if|in theory|joking|kidding|stop (?:it|that|now|building))\b)`)}
	// thereHeldNot are words of a request that would read as holding it back.
	thereHeldNot = regexp.MustCompile(`\b(?:don'?t|do not|never) stop\b[^.!?\n]*|\banything else\b`)

	makesThere = regexp.MustCompile(`^(?:` + thereNew + ` [a-z\d]|` + thereDo + ` ` + thereOne + `|take (?:the|that|this|these|those|it|them|all|both)\b ?(?:[\w'-]+ ){0,4}?(?:away|out|off|down)\b|get rid of ` + thereOne + `|clean up (?:the|my|this) (?:scene|room|model|mess)\b)`)
	wantsThere = regexp.MustCompile(`^(?:i|we)(?:'d| would)? (?:like|want|need)(?: to have)? (?:the|an?|some|more|another|two|three|four|five|six|\d+)\b`) // "I'd like a small house", but not "I need a break": sure alone
	// canThere asks what it's able to do: "can you build houses?" is about none in particular, where "can you build a house?"
	// asks for one (countsThere).
	canThere    = regexp.MustCompile(`\b(?:can|could) (?:you|u|ya) (?:also |even )?` + thereNew + ` ([\w'-]+)[^.!?\n]*\?`)
	countsThere = regexp.MustCompile(`^(?:me|us|` + thereOne + `)$`)
	// itThere is something they spoke of before, with what's done only to a thing that can be seen.
	itThere = regexp.MustCompile(`^(?:(?:align|bevel|brighten|colou?r|darken|duplicate|enlarge|flip|hang|lift|lower|mirror|paint|raise|recolou?r|render|resize|rotate|scale|shrink|smooth|stretch|texture|tilt|widen) (?:it|them|this|that|these|those|both|all|everything)|` +
		`make (?:it|them|this|that|these|those|both|all) (?:(?:a (?:bit|little|lot)|much|even|all) )?(?:bigger|smaller|larger|taller|wider|narrower|higher|lower|deeper|thicker|thinner|rounder|flatter|brighter|lighter|darker|warmer|softer|smoother|shinier|(?:dark|light|pale|deep|warm) \w+|` +
		`red|green|blue|yellow|orange|purple|pink|brown|black|white|gr[ae]y|golden|wooden|transparent))\b|^make (?:it|them|this|that|these|those|both|all) (?:a )?\d+(?:\.\d+)? ?(?:%|(?:percent|[cm]?m|metres?|meters?|feet|ft|inch(?:es)?|degrees)\b)`)
	inThere    = regexp.MustCompile(`\b(?:in|to|into|on|onto|from) (?:the |my |this )?(?:scene|viewport)\b`)
	looksThere = regexp.MustCompile(`^(?:(?:take|have) (?:a|another) (?:\w+ )?look(?: (?:at|around|over|through))?|look (?:at|around|over|through|in)|go (?:through|over|round|around)|check|inspect|examine|list|count|describe|show(?: me| us)?) ` +
		`(?:the|my|this|that|these|those|it|them|all|every|each|everything|what(?:'s| is| are)|which|how many)\b`)
	goesThere = regexp.MustCompile(`^(?:delete|remove|erase|clear|take|get|clean)\b`)
	// noneThere begins like such a request and is none.
	noneThere = regexp.MustCompile(`^(?:add (?:up|that)|make (?:sure|sense|certain|up|out)|make (?:it|this|that) (?:(?:a (?:bit|little)|much|even) )?(?:shorter|simpler|clearer|briefer|more (?:formal|concise|detailed|precise))|` +
		`put (?:simply|differently|briefly|another way|yourself)|(?:give|bring) (?:me|us)|give (?:it|that|this) (?:a|another|some) (?:try|go|shot|rest|thought|minute|moment)|(?:change|set) (?:the|my) (?:subject|topic|mind|record)|` +
		`(?:make|create|generate|paint|design|build) (?:(?:me|us) )?(?:an?|the|some|another|two|three) (?:[\w'-]+ ){0,3}?` + thereSeen + `)\b`)
	// What a request is about stands between its verb and what comes after it (thereAbout). Things also go into a list or a
	// letter of theirs, a table of sizes is none to sit at, and a character for a novel is written.
	thereVerb  = regexp.MustCompile(`^(?:(?:take|have) (?:a|another) (?:\w+ )?look|(?:i|we)(?:'d| would)? (?:like|want|need)|[\w']+)(?: (?:at|through|over|around|round|in|up|of|me|us|together))*\s*`)
	thereStop  = regexp.MustCompile(`[,;:.!?()]|\s[-–—]\s|(?:^|\s)(?:for|about|with|from|in|on|at|of|to|into|onto|by|under|over|above|below|beside|behind|next|near|between|around|along|against|like|as|that|which|who|where|when|while|if|and|or|but|so|because|without|until|before|after|showing|listing|containing|describing)\b`)
	thereWords = regexp.MustCompile(`\b` + thereWritten + `\b`)
	thereInto  = regexp.MustCompile(`\b(?:to|in|into|on|onto) (?:my|our|the|your|this|that) (?:[\w'-]+ ){0,2}?` + thereKept + `\b|\btables? (?:of|showing|listing|comparing|that (?:shows|lists|compares))\b|\bin(?:to)? an? (?:[\w-]+ )?(?:tables?|` + thereKept + `)\b|` +
		`^(?:delete|remove|erase|take|cut|copy|move) .*?\b(?:from|off|out of) (?:my|our|the|your|this|that) (?:[\w'-]+ ){0,2}?` + thereKept + `\b|` +
		`\bfor (?:my|our|the|this|an?) (?:[\w'-]+ ){0,2}?(?:novel|stor(?:y|ies)|books?|poems?|essays?|presentation|article|blog)\b`)
	thereTells = regexp.MustCompile(`\b(?:tell|explain|describe|suggest|recommend|advise|let (?:me|us) know|what (?:do|would) you|in (?:your own |a few |one |plain |simple )?(?:words|a sentence|sentences?))\b`)

	// scriptAsked is a message about the script itself, which is to be read then.
	scriptAsked = regexp.MustCompile(`\b(?:scripts?|code|snippets?|python|add-?ons?|functions?)\b`)
	// elseThere is what lies outside such a program. What's to be saved there may well be its own file (savesThere).
	elseThere = regexp.MustCompile(`\b(?:files?|folders?|director(?:y|ies)|downloads|documents|desktop|clipboard|spreadsheets?|pdfs?|zips?|disk|drive|terminal|finder|e-?mails?|inbox|calendar|reminders?|remind (?:me|us)|timer|alarm|browser|internet|online|the web|web ?(?:sites?|pages?)|` +
		`renders|exports|backups|screenshots|(?:shopping|to-?do) lists?|passwords?)\b|\b(?:my|this) (?:computer|mac|macbook|pc|laptop|phone|screen)\b|\bmy (?:[\w'-]+ ){0,2}?(?:photos?|pictures?|videos?|recordings?|music|songs?|invoices?|receipts?|accounts?)\b|~/|/users/|/home/|\b[a-z]:\\|https?://|(?:^|[\s"'(])` + askNamed + `\b`)
	savesThere = regexp.MustCompile(`(?:,\s*|\s)(?:and |then |and then )?save (?:it|this|that|everything|the (?:file|scene|project|room|model))\b[^.!?\n]*`)
)

// asksThere reads what a message asks of an open program.
func asksThere(p *outsideProgram, text string) (a thereAsk) {
	s := askText(text)
	if s == "" || scriptAsked.MatchString(s) || wantsWords(text) {
		return a
	}
	s = savesThere.ReplaceAllString(s, " ")
	if p.InFile != nil {
		s = p.InFile.ReplaceAllString(s, " in the scene ")
	}
	if elseThere.MatchString(s) || asksForTools(s, func(tool string) bool { return tool != "computer" }) { // whose screen and open apps may be the program's
		return a
	}
	a.here = true
	s = thereHeldNot.ReplaceAllString(s, " … ")
	if m := canThere.FindStringSubmatch(s); thereAsks.held.MatchString(s) || m != nil && !countsThere.MatchString(m[1]) {
		return a
	}
	todo, wants := asksOf(s, thereAsks)
	for _, w := range wants {
		if wantsThere.MatchString(w) && !strings.Contains(w, "?") && p.isThing(w) {
			todo = append(todo, w)
		}
	}
	for _, r := range todo {
		makes, looks := makesThere.MatchString(r) && !noneThere.MatchString(r) || wantsThere.MatchString(r), looksThere.MatchString(r)
		switch {
		case !makes && !looks:
		case thereWords.MatchString(thereAbout(r)), thereInto.MatchString(r): // "a plan first", "eggs to my shopping list"
			a.words = true
		case makes:
			a.makes, a.sure, a.throws = true, a.sure || p.isThing(r), a.throws || goesThere.MatchString(r)
		default:
			a.looks = true
		}
	}
	a.words = a.words || thereTells.MatchString(s)
	return a
}

// thereAbout is what a request is about: the words between its verb and what comes after it.
func thereAbout(r string) string {
	about := thereVerb.ReplaceAllString(r, "")
	if at := thereStop.FindStringIndex(about); at != nil {
		about = about[:at[0]]
	}
	return about
}

// isThing says whether a request is about something that's made in the program, or done to what's open there.
func (p *outsideProgram) isThing(r string) bool {
	return p.Things != nil && p.Things.MatchString(thereAbout(r)) || itThere.MatchString(r) || inThere.MatchString(r) || strings.Contains(r, "in "+strings.ToLower(p.Name))
}

// ---------- what an answer leaves undone ----------

// programLoop is what a reply needs watching for in such a chat (ollamaLoop; nil: the chat works in no program).
type programLoop struct {
	name        string // the program's
	looks, runs string // what the chat calls the tool to begin with, and the one that runs a script
	script      string // a word every such script has
	alone       bool   // the chat has no other tools
	own         bool   // it works in one of its own (programs_own.go)
	asks        thereAsk
	call        string // the one that does what they asked for ("": they asked for nothing of the kind)
	cant        *regexp.Regexp
	broke, some bool   // the last script went wrong, and a call that came to nothing may have done something by then
	shut        bool   // the last call didn't get as far as the program: it isn't open, or it was switched off
	soon        string // what was left undone, once that's been noticed
	perhaps     bool   // and they may not have asked for it
}

const thereDone = `(?:added|built|created|made|modell?ed|sculpted|placed|put|positioned|moved|scaled|resized|rotated|deleted|removed|renamed|painted|colou?red|textured|shaded|lit|set|arranged|furnished|decorated|changed|updated|replaced|applied|assigned|adjusted|` +
	`fixed|mended|finished|completed|cleared|cleaned|rendered|duplicated|raised|lowered|enlarged|shortened|widened|brightened|darkened|hung|filled)\b`

var (
	// madeThere is an answer saying that something was made or changed there. "The lamp is placed low" only tells how it
	// stands. wrongThere is one that says it can't, that it didn't, or that not all went well.
	madeThere = regexp.MustCompile(`(?i)\bI(?:['’]ve| have)?(?: just| now| also| successfully)* ` + thereDone + `|\b(?:has|have|was|were) (?:(?:been|now|just|successfully|all|both) )*` + thereDone +
		`|(?:['’]s|\b(?:is|are)) (?:(?:now|successfully|all|both) )+` + thereDone + `|(?:['’]s|\b(?:is|are)) (?:(?:now|all|both) )*(?:done|ready|finished|completed?|in place)\b|^\W*(?:all )?(?:done|finished)\b`)
	wrongThere = regexp.MustCompile(`(?i)n['’]t\b|\b(?:not|cannot|unable|fail(?:s|ed)?|errors?|wrong|broke|unfortunately|sorry|already)\b`)
	// mayIThere is one that waits for the person's word before it runs its script.
	mayIThere = regexp.MustCompile(`(?i)\b(?:run|execute|go ahead|proceed|start|begin|apply|continue|do (?:it|this|that))\b[^.!?\n]*\?`)
)

// cantThere is a model saying that it can't work in a program: "I can't run scripts in Blender for you". One that says "I
// can't do that here: I only work in Blender" is right.
func cantThere(name string) *regexp.Regexp {
	return regexp.MustCompile(cantNot + `(?:[\w'’-]+,? ){0,12}?(?:in|into|inside|within|with|to|of|on|via|through|like|as|open|use|run|access|control|operate|launch|start|see|reach) (?:your |the |an? )?(?:(?:open|running|live|local|actual|real) )?` + regexp.QuoteMeta(name) + `\b`)
}

func newProgramLoop(asked string, tools []string) *programLoop {
	l := &programLoop{alone: true}
	var works *outsideProgram
	for _, n := range tools {
		p, tool := programToolNamed(n)
		if p == nil {
			l.alone = false
			continue
		}
		l.own = l.own || p.Of != "" // (most of its tools are called as the open one's are)
		switch works = p; {
		case tool == p.Runs:
			l.runs = n
		case len(p.First) > 0 && tool == p.First[0]:
			l.looks = n
		}
	}
	if l.runs == "" || l.looks == "" {
		return nil
	}
	l.name, l.script, l.cant, l.asks = works.Name, works.Script, cantThere(works.Name), asksThere(works, asked)
	said := requestWords(asked)
	if l.alone || slices.ContainsFunc(works.About, func(w string) bool { return said[w] }) {
		if l.asks.makes {
			l.call = l.runs
		} else if l.asks.looks {
			l.call = l.looks
		}
	}
	return l
}

// asksNothing is for a message that may be about something else in its chat: nobody is sent into the program for it then.
func (l *programLoop) asksNothing() {
	if l != nil {
		l.asks, l.call = thereAsk{}, ""
	}
}

func (l *programLoop) saidItCant(words string) bool {
	return l != nil && l.asks.here && !l.shut && cantFind(l.cant, words)
}

// onlyIt says whether the chat has the program's tools and no others, so that the rest of this computer is closed to it.
func (l *programLoop) onlyIt() bool { return l != nil && l.alone }

// isAsked says whether the message is plainly about something in the program.
func (l *programLoop) isAsked() bool { return l != nil && l.call != "" }

// did notes a call that was run (ollamaLoop.did).
func (l *programLoop) did(c ToolCall) {
	if p, _ := programToolNamed(c.Name); l == nil || p == nil {
		return
	}
	l.shut = c.Error && (strings.HasSuffix(c.Shown, programShut) || strings.HasSuffix(c.Shown, programOff))
	l.some = l.some || c.partly
	if c.Name == l.runs {
		l.broke = c.Error && !l.shut && !strings.HasSuffix(c.Shown, programLate)
	}
}

// tooSoon says whether an answer stands in place of the work: it has the script in it that nothing ran, it says that
// something was made when nothing was, or when the last script went wrong, or nothing was called at all though it was
// plainly to be done. called: the reply has called something; made: and changed something.
func (l *programLoop) tooSoon(words string, called, made bool) bool {
	if l == nil {
		return false
	}
	if l.soon, l.perhaps = "", l.asks.makes && !l.asks.sure; l.call == "" || l.shut || made && !l.broke || strings.TrimSpace(words) == "" {
		return false
	}
	code := claimCode.FindAllString(words, -1)
	says := notQuoted(claimCode.ReplaceAllString(words, "\n"))
	if l.asks.throws && doubts.MatchString(says) { // it warns them
		return false
	}
	claims := l.asks.makes && saysMade(says)
	switch {
	case slices.ContainsFunc(code, func(c string) bool { return strings.Contains(c, l.script) }) && !mayIThere.MatchString(says):
		l.soon = "the script in your answer didn't run, and the person sees nothing of it in " + l.name + "."
	case l.broke && claims:
		l.soon, l.perhaps = "your last script went wrong in "+l.name+", and what comes after that line wasn't done.", false
	case called && !l.broke && !l.some && claims:
		l.soon = "your calls only looked, and nothing was changed in " + l.name + "."
	case !called && len(code) == 0 && (claims || !l.perhaps && l.owesIt(says)):
		if l.soon = "nothing was done in " + l.name + "."; l.perhaps {
			l.soon = "you called nothing that does."
		}
	default:
		return false
	}
	return true
}

// owesIt says whether an answer in words alone is none to what was asked for. It may be when they asked for words too, when
// it says that it can't or didn't, or when it asks the person something.
func (l *programLoop) owesIt(says string) bool {
	return !(l.asks.makes && l.asks.words) && !wrongThere.MatchString(says) && !asksBack.MatchString(offersMore.ReplaceAllString(says, " ")) && (!l.asks.throws || goes.MatchString(says))
}

// undoneLine has the model do what tooSoon found undone (ollamaLoop.undoneLine). Where it isn't sure that they asked for
// anything there it names no call, which a small model would make whatever stands around it: it's only to say what's so.
func (l *programLoop) undoneLine() string {
	if l.perhaps {
		return claimMark + " in " + l.name + ": " + l.soon + " Answer them again, and say plainly what's done and what isn't. If they may want something done there, ask them what.]"
	}
	return undoneMark + ": " + l.soon + " Call " + l.call + " now, and go on from what it gives." + yesFirst(l.call) + "]"
}

// claimsStill says whether a reply ends on saying that something was made there when nothing was: the person is told then.
func (l *programLoop) claimsStill(words string, made bool) bool {
	return l != nil && l.asks.makes && l.call != "" && !made && !l.some && saysMade(notQuoted(claimCode.ReplaceAllString(words, "\n")))
}

// saysMade says whether an answer says that something was made or changed there: "I've put a plan together" doesn't.
func saysMade(says string) bool {
	return !wrongThere.MatchString(says) && slices.ContainsFunc(claimLines.Split(says, -1), func(s string) bool {
		s = s[strings.LastIndex(s, "?")+1:]
		return madeThere.MatchString(s) && !thereWords.MatchString(s)
	})
}
