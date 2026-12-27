package main

// Who is wrong, the work or the check? (twins_try.go). On 19 games that ran, 21 of Remus's checks came out wrong, and all
// but one of those were wrong themselves: one pressed keys the page never hears, one walked the wrong way by the page's
// axes, one put a wolf into the campfire, which pushed it aside, and most looked too early. Romulus, asked to put right
// what's wrong, bent the games to them: digging on a block island worked before that and not after, and all the checks
// came out right (Dec 26 2026).
//
// So before anything is changed Remus looks again at what came out wrong, with nothing to do but say who's wrong. He
// follows each check through the code as it runs. A check that's wrong itself he writes anew, and that one runs in its
// place: only when it comes out right is the work cleared of it. Asked just who's wrong, he had seen that a check stopped
// forty centimeters short of a crypt's door, and looked no further; nobody could go through that door from anywhere.
// What's wrong with the work goes to Romulus with what he saw.

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

const (
	doubtRoom   = 6_144 // tokens he may write over them
	doubtShows  = 2_200 // characters of a check he's shown
	doubtTells  = 900   // characters of what he says of a check that go on to Romulus,
	doubtTold   = 1_500 // and that go along to him when he had asked to see something
	doubtRounds = 2     // times he may put the same one right,
	doubtLooks  = 2     // and ask to see what things held in it
	doubtValues = 8     // that many of them at once
)

const twinDoubt = `Somebody who has never used it wrote checks for it, and Chimera ran %s. These came out wrong:%s

Who is wrong, the WORK or the check? Both happen, and the first time it's more often the check. A check is wrong when
%s
%s

Take them one after the other. Follow the check through the WORK's code as it would run, in two to five short sentences: what it sets or asks, what the WORK's own code does with that, and why it came out so. Then a sentence that begins with "By hand:". %s That decides: when they get what they asked for, the check is wrong, and when they don't, the WORK is, however clumsily the check went about it. Then give one line, which is one of these:

VERDICT 1: WORK ` + "`the one line of the WORK that does it wrong, copied exactly`" + ` and what the person would run into

VERDICT 1: CHECK

when the check is wrong. Right under that goes the check anew, whole, written as it stands above, in a ` + "```%s" + ` block: it tests the same thing, by the numbers its line names, set up so that the WORK's own code gets to it, and what it pressed or clicked it still does. It runs in place of the old one. Leave the block out when nobody asked for what the check wants.%s`

// doubtSee is the third way out, on a page: he's shown what things held. A check had stopped a train right at a station,
// and nobody got on. He went through the code, found that it had to work, wrote "I cannot find a page bug", and guessed
// that the check was wrong. Each of the six stations had counted as left behind since the first frame, and one look at
// that would have told him.
const doubtSee = `

VERDICT 1: SHOW ` + "`speed`, `doors[0].open`" + `

when the code says that it should have come out right, or you can't tell what happened. Never guess then. Name up to 8 of the page's own variables, or things in them, that the lines you followed go by. Chimera runs the check once more and tells you what each held as it began and when it went wrong, and you decide after that.`

// doubtLook is what he's asked first of a check that he has put right and that came out wrong all the same: not who's wrong,
// only what he wants to see. Left to himself he mostly didn't look, and changed the check once more for another guess.
const doubtLook = `Somebody who has never used it wrote checks for it, and Chimera ran them on the page. You have put right what was wrong with these, and they came out wrong all the same:%s

Don't guess again: look. By which of the page's own variables does it go whether that comes out right? Follow the lines that should have made it so, and take what stands in their conditions as well. Name up to 8 of them for each check, as they can be read in the page, and nothing else, like this:

VERDICT 1: SHOW ` + "`speed`, `doors[0].open`, `doors[0].locked`" + `

Chimera runs the check once more and tells you what each held as it began and when it went wrong.`

const doubtPage = `- it puts a thing where the WORK's own loop moves it on or sets it anew in the next frame, or where something else pushes it away,
- it walks, turns or aims another way than the WORK's code does with those keys or angles, or stops short of the place,
- it looks before the WORK had the time for it, or wants an exact number of something that goes on by itself,
- it sets a number by hand on which the WORK only acts where the thing really happens,
- it wants something the request doesn't hold (nobody said what a touched wall does, so that's for its maker to choose), or looks at how a thing is made (which objects, how many lights) instead of what comes of it.`

const doubtCode = `- it expects something else than what was asked for comes to, worked out by hand,
- it calls the WORK another way than it's made for, or with what nobody would give it,
- it wants something nobody asked for: an error of a certain kind, a certain wording, another shape of the result.`

// doubtAsk is what he's asked of the checks that came out wrong. look: only what he wants to see of them.
func doubtAsk(p twinPiece, asked string, wrong []twinCheck, page, look bool) string {
	var b strings.Builder
	see, saw := false, false
	lang := map[bool]string{true: "js", false: "python"}[page]
	for i, c := range wrong {
		b.WriteString(fmt.Sprintf("\n\n%d. %s", i+1, c.Name) + codeShown(c.Code, lang) + "\nIt came out wrong: " + sentence(c.Said))
		if len(c.Saw) == 3 {
			b.WriteString(sawWords(c.Saw, p))
			if c.told != "" {
				b.WriteString("\nAnd this is what you wrote as you asked for that:" + codeShown(c.told, "text"))
			}
		} else if c.Was != "" {
			b.WriteString("\nJust then: " + c.Was)
		}
		if c.Its != "" {
			b.WriteString(itsSaid + c.Its)
		}
		b.WriteString(inWaySaid(c))
		for _, like := range c.like {
			b.WriteString("\nThis one came out right, and it goes by the same thing. On a page that works both are so: " + like.Name + codeShown(like.Code, lang))
		}
		if c.fair != nil {
			b.WriteString("\nYou have put it right like this, and so it comes out right:" + codeShown(c.fair.Code, lang) + "\n" + c.note)
		} else if c.note != "" {
			b.WriteString("\n(" + c.note + ")")
		} else if c.anew > 0 {
			b.WriteString("\n(That's the check as you put it right, and it came out wrong all the same.)")
		}
		see, saw = see || c.looks < doubtLooks, saw || len(c.Saw) == 3
	}
	if f := wrong[0].First; f != "" {
		b.WriteString("\n\nAnd this is what the page's own variables did without any check, " + f + ". (That's what the person begins with.)")
	}
	if look {
		return twinHead(p, asked) + fmt.Sprintf(doubtLook, b.String())
	}
	work, how, wrongWhen, workWhen := "code", "them beside it", doubtCode, "The WORK is wrong when somebody who uses it as they asked would get the wrong thing, or nothing."
	byHand := "It says what somebody gets who uses it for just this, the way they asked for it."
	if page {
		byHand = "It goes through the same for the person, who has only the keys and the mouse, sets nothing from inside, and begins with what the page's variables hold after its first second. Take the condition in the code that has to come true for them, put those values in, and say what it gives."
		work, how, wrongWhen = "page", "each one on the page, loaded afresh and past its start screen, among the page's own code: the variables of its script are there to read and to set, inside a module too", doubtPage
		workWhen = "The WORK is wrong when it happens to the person too, who has only the keys, the mouse and the screen: a door nobody can ever go through, a hit that never counts. What was already so when the check began, the WORK did by itself, and the person meets it too: a door that's locked before anybody has come near it. What only a check can bring about, by setting things from inside, is the check's own fault."
	}
	if slices.ContainsFunc(wrong, func(c twinCheck) bool { return c.InWay != "" }) {
		workWhen += "\n\nWhat Chimera saw at the page's lines is measured, not worked out: where the code seems to say something else, go by that."
	}
	if saw {
		workWhen += "\n\nYou have seen now what things held. Go by that, not by what the code should have done: which of those values isn't as it has to be for this to work, since when, and which of the lines that set it made it so?"
	}
	s := fmt.Sprintf(twinDoubt, how, "\x01", wrongWhen, workWhen, byHand, lang, map[bool]string{true: doubtSee}[page && see])
	s = strings.NewReplacer("VERDICT 1: WORK", "VERDICT 1: "+strings.ToUpper(work), "WORK", work, "\x01", b.String()).Replace(s)
	return twinHead(p, asked) + s + "\n\nNow go through " + map[bool]string{true: "the check", false: "the checks, one after the other"}[len(wrong) == 1] + ", each with its VERDICT line at the end."
}

// doubtOnly asks for those lines when he ran out of room over it, or left some out.
const doubtOnly = "\n\n[Chimera: this is what you wrote over it, and not every check has its line. Give only the VERDICT lines now, one for each check, from what you had worked out.]\n\n"

// fenceEndRe is the line that ends a block of code.
var fenceEndRe = regexp.MustCompile("^\\s*(?:`{3,}|~{3,})[^\\n]*")

var verdictRe = regexp.MustCompile(`(?m)^[^\w\n]*VERDICT\s*(\d+)[^\w\n]*(CHECK|PAGE|CODE|SHOW)\b`)

// verdict is what he says of a check, looking at it again: that the work is wrong, or the check, and why. anew is that
// check as he'd have it ("": he'd leave it out). Or he wants to see what things held in it first (see).
type verdict struct {
	work      bool
	why, anew string // (why he wants to see something: all he wrote before it)
	see       []string
}

// valuesIn are what he wants to see, from the rest of that line: each in backticks, or else with commas between them.
func valuesIn(s string) (see []string) {
	parts := inlineTicksRe.FindAllStringSubmatch(s, -1)
	if parts == nil {
		depth, from := 0, 0
		for i := 0; i <= len(s); i++ {
			if i == len(s) || s[i] == ',' && depth == 0 {
				parts = append(parts, []string{"", s[from:i]})
				from = i + 1
			} else if strings.IndexByte("([{", s[i]) >= 0 {
				depth++
			} else if strings.IndexByte(")]}", s[i]) >= 0 {
				depth--
			}
		}
	}
	for _, m := range parts {
		if v := strings.Trim(m[1], " \t;."); v != "" && len(v) <= 160 && len(see) < doubtValues && !slices.Contains(see, v) {
			see = append(see, v)
		}
	}
	all := see
	see = nil
	for _, n := range []string{"[0]", "[1]", "[2]"} {
		for _, v := range all {
			if w := loopsRe.ReplaceAllString(v, n); len(see) < doubtValues && !slices.Contains(see, w) {
				see = append(see, w)
			}
		}
	}
	return see
}

// loopsRe is one of many as a loop has it: souls[i]. Outside that loop there's no i. He was told that it can't be read, took
// that for what had been wrong with his check, and never found out why (Dec 26 2026). So he's shown the first ones.
var loopsRe = regexp.MustCompile(`\[[a-z]\]`)

var inlineTicksRe = regexp.MustCompile("`([^`\n]+)`")

// sawWords is what those things held, each with the lines of the page that set it. A model asked for the right one, was
// told that stations[0].missed was true from the beginning on, and still blamed the check: the line that sets it, "dz < -20"
// with every station 95 ahead, was one of three hundred.
func sawWords(saw [][]string, p twinPiece) string {
	var b strings.Builder
	b.WriteString("\nWhat you asked to see, as the check began and when it went wrong (what's already so as it begins is the page's own doing):")
	for i, name := range saw[0] {
		if i >= len(saw[1]) || i >= len(saw[2]) {
			break
		}
		held := saw[1][i] + ", then " + saw[2][i]
		if saw[1][i] == saw[2][i] {
			held = saw[1][i] + " all along"
		}
		b.WriteString("\n- " + inlineCode(name) + ": " + held)
		if set := setOn(p.files, name); set != "" {
			b.WriteString(". Set on " + set)
		}
	}
	return b.String()
}

var (
	seeTailRe = regexp.MustCompile(`(?:\.(?:length|size)|\[[^\[\]]*\])$`)
	seeNameRe = regexp.MustCompile(`^(?:[\w$]+(?:\[[^\[\]]*\])*\.)*?(?:([A-Za-z_$][\w$]*)(?:\[[^\[\]]*\])*\.)??(?:([A-Za-z_$][\w$]*)(?:\[[^\[\]]*\])*\.)?([A-Za-z_$][\w$]*)$`)
)

// setRe finds in code what sets the thing a name like stations[0].missed stands for; nil when it's no such name.
func setRe(name string) *regexp.Regexp {
	for seeTailRe.MatchString(name) {
		name = seeTailRe.ReplaceAllString(name, "")
	}
	m := seeNameRe.FindStringSubmatch(name)
	if m == nil {
		return nil
	}
	owner, last := regexp.QuoteMeta(m[2]), regexp.QuoteMeta(m[3])
	const op = `\s*(?:=(?:[^=>]|$)|[-+*/%|&^]=|\*\*=|\+\+|--)`
	const list = `\.(?:push|pop|shift|unshift|splice|fill|sort|set|add|delete|clear|copy|length\s*=)\b`
	const one = `(?:\[[^\[\]\n]*\])?`                                                                 // one of a list: blocks[i] = id
	what := `(?:^|[^\w$.])` + last + `(?:` + one + op + `|` + list + `)|(?:\+\+|--)\s*` + last + `\b` // a name of its own
	if owner != "" {
		what = `\.` + last + `(?:` + one + op + `|` + list + `)|(?:\+\+|--)\s*[\w$.\[\]]+\.` + last + `\b`
		if len(m[3]) == 1 { // position.z: by its owner too, or it would be anybody's z
			if owner = `\b` + owner; m[1] != "" { // and train.position.z by the train's
				owner = `\b` + regexp.QuoteMeta(m[1]) + `\.` + owner
			}
			what = owner + `\.` + last + op + `|` + owner + `\.(?:set|copy|add\w*|sub\w*|lerp\w*|multiply\w*|apply\w*)\(`
		}
	}
	re, err := regexp.Compile(what)
	if err != nil {
		return nil
	}
	return re
}

// setOn are the lines of the code that set what a name like stations[0].missed stands for, the first four; "" when none
// does, or it's no such name.
func setOn(files []codeFile, name string) string {
	re := setRe(name)
	if re == nil {
		return ""
	}
	var on []string
	n := 0
	for _, f := range files {
		for i, l := range strings.Split(f.Text, "\n") {
			at := re.FindStringIndex(l)
			if at == nil {
				continue
			}
			if n++; n <= 4 {
				where := fmt.Sprintf("line %d", i+1)
				if len(files) > 1 {
					where = "`" + f.Name + "`, " + where
				}
				on = append(on, where+": "+inlineCode(clipLine(l, at[0]+1)))
			}
		}
	}
	if n > 4 {
		on = append(on, fmt.Sprintf("%d more", n-4))
	}
	return strings.Join(on, "; ")
}

// seeing is a check that notes what those things hold as it begins and when it goes wrong.
func seeing(c twinCheck, see []string) string {
	name, _ := json.Marshal(c.Name)
	names, _ := json.Marshal(see)
	return "check(" + string(name) + ", async (T) => {\n  const see = " + string(names) + ", began = T.look(see);\n  try {\n    await (" + strings.TrimRight(strings.TrimSpace(c.Code), ";") +
		"\n)(T);\n  } catch (e) {\n    e.saw = [see, began, T.look(see)];\n    throw e;\n  }\n});"
}

// verdictsIn are the ones an answer about those checks holds, by the check's number. When he gives two of one, the later
// counts if he asks to see something after all, has put the check right after all, or finds it's the work after all; a
// check written out once more as it was, or named again at the end, says nothing new.
func verdictsIn(answer string, checks []twinCheck, page bool) map[int]verdict {
	all := map[int]verdict{}
	from := 0
	found := verdictRe.FindAllStringSubmatchIndex(answer, -1)
	same := len(found) == len(checks) && !slices.ContainsFunc(found, func(m []int) bool { return answer[m[2]:m[3]] != "1" }) // "VERDICT 1" under each, as in the example
	for i, m := range found {
		n, _ := strconv.Atoi(answer[m[2]:m[3]])
		if same {
			n = i + 1
		}
		end, till := m[1], len(answer)
		if j := strings.IndexByte(answer[end:], '\n'); j >= 0 {
			end += j
		} else {
			end = len(answer)
		}
		if i+1 < len(found) {
			till = found[i+1][0]
		}
		// Why: the words of its line, else the paragraph before it.
		why, told := strings.Trim(answer[m[1]:end], " \t*_:;,.–—-"), strings.TrimSpace(answer[from:m[0]])
		if before := told; len(why) < 40 {
			if j := strings.LastIndex(before, "\n\n"); j >= 0 {
				before = before[j+2:]
			}
			why = strings.TrimSpace(before + " " + why)
		}
		if len(why) > doubtTells {
			why = "…" + strings.ToValidUTF8(why[len(why)-doubtTells:], "")
		}
		v := verdict{work: answer[m[4]:m[5]] == "PAGE" || answer[m[4]:m[5]] == "CODE", why: why}
		if from = end; answer[m[4]:m[5]] == "SHOW" {
			v.see = valuesIn(answer[m[1]:end])
			if v.see == nil {
				continue
			}
			if v.why = told; len(told) > doubtTold {
				v.why = "…" + strings.ToValidUTF8(told[len(told)-doubtTold:], "")
			}
		}
		if !v.work && v.see == nil && end < till {
			blocks := codeBlocks(answer[end:till])
			for k := len(blocks) - 1; k >= 0 && v.anew == ""; k-- { // "that's too weak, let me write it properly": the last that is one
				b := blocks[k].Body
				v.anew = checksIn("```\n"+b+"\n```", page)
				if body := strings.TrimRight(strings.TrimSpace(b), ";"); v.anew == "" && page && checkBodyRe.MatchString(body) {
					v.anew = body // only what it does, as he was shown it
				}
				if j := strings.LastIndex(answer[end:till], b); (v.anew != "" || k == 0) && j >= 0 { // what comes after it is about the next one
					from = end + j + len(b)
					if m := fenceEndRe.FindStringIndex(answer[from:till]); m != nil {
						from += m[1]
					}
				}
			}
		}
		if n >= 1 && n <= len(checks) && checks[n-1].Code != "" && strings.Contains(noSpace(v.anew), noSpace(checks[n-1].Code)) {
			v.anew = "" // as it was
		}
		was, had := all[n]
		if back := !was.work && was.see == nil && was.anew == ""; !had || v.see != nil && was.see == nil || v.anew != "" && was.anew == "" || v.work && back {
			all[n] = v
		}
	}
	return all
}

// wholePageRe is where he begins to write out the page as it should be. Nobody asked him for that: one had seen in four
// sentences what kept a train's passengers from getting on, and then wrote for three minutes.
var writesPageRe = regexp.MustCompile("(?i)```\\w*\\s*(?:<!doctype html|<html\\b)")

// blind says of a check that he has put it right, that it came out wrong all the same, and that he hasn't asked to see why.
func blind(c twinCheck) bool { return c.anew > 0 && c.looks == 0 }

// byItself says of a check that he has put right that it does by itself now what the person should have brought about, and
// what it had pressed for that at first ("": nothing of the kind). One had pressed E to build a block, and there was none.
// He wrote that building works in normal play and had the check call the page's setBlock() instead: that came out right, and
// nobody could build anything (Dec 26 2026).
func byItself(p twinPiece, was, is string) string {
	pressed := pressesRe.FindString(blankScript(was))
	if at := pressesRe.FindStringIndex(blankScript(was)); at != nil {
		pressed = was[at[0]:at[1]]
	}
	if pressed == "" || pressesRe.MatchString(blankScript(is)) {
		return ""
	}
	for _, f := range p.files {
		s := scriptOf(f.Text)
		var reads []*regexp.Regexp
		for _, name := range whyNames(blankScript(s.spelled(inIts(assertsIn(is), is)))) {
			if re := setRe(name); re != nil && len(name) > 1 {
				reads = append(reads, re)
			}
		}
		for _, c := range checkCallRe.FindAllStringSubmatch(blankScript(is), -1) {
			if fn := c[2]; c[1] != "" || strings.Contains(was, fn+"(") || s.does(fn) == "" || s.heard(fn) {
				continue
			}
			does := blankScript(s.spelled(c[2] + "()"))
			if slices.ContainsFunc(reads, func(re *regexp.Regexp) bool { return re.MatchString(does) }) {
				return "You had put it right so that it calls " + inlineCode(c[2]+"()") + " by itself, where it has " + inlineCode(pressed) + " here. Of course that came out right: it did what this should have brought about, and says nothing of what the person gets. So this one counts"
			}
		}
	}
	return ""
}

// pressesRe is something a check does as a person would.
var pressesRe = regexp.MustCompile(`\bT\.(?:key|down|click|tap|drag|type)\([^()\n]*\)|\bdispatchEvent\(|\.click\(\)`)

// heard says whether a function of the page's is what a key or the pointer sets off.
func (s script) heard(fn string) bool {
	if regexp.MustCompile(`(?:\baddEventListener\([^,\n]*,\s*|\.on\w+\s*=\s*)` + regexp.QuoteMeta(fn) + `\b`).MatchString(s.code) {
		return true
	}
	for _, at := range s.callsOf(fn, 40) {
		from, to := at, at+strings.IndexByte(s.code[at:]+"\n", '\n')
		for range 3 { // with the two lines before it: `case "KeyE":`
			from = strings.LastIndexByte(s.code[:max(0, from)], '\n')
		}
		if hearsRe.MatchString(s.said[max(0, from):to]) {
			return true
		}
	}
	return false
}

var hearsRe = regexp.MustCompile(`\b(?:key|code|button)\s*===?\s*["'0-9]|\bcase\s+["']|\b(?:[Kk]eys?|held|pressed|isDown|input|down|buttons?)\s*[.\[(]|\baddEventListener\(|\.on\w+\s*=|["']?\b(?:Key[A-Z]|Arrow\w+|Space|Enter)["']?\s*:`)

// alike are those of some checks that came out right that go by the same thing as this one, two at most. A boat turned left
// with both arrows. The check of the right one wanted its heading to go down, and it went up; seen by itself that looked
// like a mistake about which way is which, so he turned the check around, while the left one's wanted the very same
// (Dec 26 2026).
func (c twinCheck) alike(some []twinCheck) (all []twinCheck) {
	goesBy := func(c twinCheck) (names []string) {
		blank := blankScript(c.Code)
		for _, name := range whyNames(assertsIn(blank)) {
			if !regexp.MustCompile(`\b(?:const|let|var)\b[^;=]*\b` + regexp.QuoteMeta(strings.Split(name, ".")[0]) + `\b`).MatchString(blank) {
				names = append(names, name)
			}
		}
		return names
	}
	mine := goesBy(c)
	for _, o := range some {
		if len(all) < 2 && len(o.Code) < 1200 && slices.ContainsFunc(goesBy(o), func(name string) bool { return slices.Contains(mine, name) }) {
			all = append(all, o)
		}
	}
	return all
}

// gotOn says whether the very checks that were wrong the time before are wrong now, and one of them gets further through
// what it wants, none less far: then the last change did something. One went through all four arrow keys of a boat. Once
// the down arrow was mended it stopped at the right one, which turned left, and that was what was really wrong; but the
// same check was still wrong, so the change was taken out again as good for nothing (Dec 26 2026).
func (t *twins) gotOn(wrong []twinCheck) bool {
	was, on := t.got, len(wrong) > 0 && len(wrong) == len(t.got)
	t.got = map[string]int{}
	further := false
	for _, c := range wrong {
		n, had := was[c.key()]
		on, further = on && had && c.got >= n, further || c.got > n
		t.got[c.key()] = c.got
	}
	return on && further
}

// inVain says what Romulus had to say of his last change when the very checks that were wrong before it are wrong all the
// same and none of them gets further ("": it isn't so, or he has looked again twice). In a graveyard he had found out why
// the ghost could touch only once, and mended it. But the check waited for a moment that no picture shows, since the ghost
// touched again the instant it could, and so the right repair was taken out as good for nothing (Dec 26 2026).
func (t *twins) inVain(wrong []twinCheck) string {
	last := t.last()
	if last.Fixed == "" || len(wrong) != len(t.got) || t.vain >= 2 {
		return ""
	}
	for _, c := range wrong {
		if n, had := t.got[c.key()]; !had || c.got > n {
			return ""
		}
	}
	t.vain++
	return last.Fixed
}

// key is a check as it stands: put right, it's another one.
func (c twinCheck) key() string { return c.Name + "\x00" + c.Code }

// wanted says whether a check is still one to run: not one of those he took back.
func (t *twins) wanted(name string) bool { return !t.off[name] }

// knows keeps the names of all the checks there have been.
func (t *twins) knows() {
	if t.sure == nil {
		t.sure, t.off, t.known = map[string]string{}, map[string]bool{}, map[string]bool{}
	}
	for name := range t.went {
		t.known[name] = true
	}
}

// droppedPart says of a check that he has put right that it no longer looks at what had come out wrong, and what that was ("":
// it still does, or that can't be told). One had asked whether wood feeds the fire. It didn't, he took that for a mistake
// of the check, and as he put it right it asked whether the score goes up, which it did (Dec 26 2026). And where the third
// ship on the rocks should have ended the night, it was the fourth one that did, so he made it four.
func droppedPart(was, is twinCheck) string {
	had, now := numbersIn(blankScript(assertsIn(was.Code))), numbersIn(blankScript(assertsIn(is.Code)))
	for _, n := range numbersIn(was.Name) {
		if slices.Contains(had, n) && !slices.Contains(now, n) && (slices.Contains(now, n+1) || slices.Contains(now, n-1)) {
			return fmt.Sprintf("the %d its line names", n)
		}
	}
	of := wantedRe.ReplaceAllString(strings.TrimSpace(was.of), "$1$2")
	last := func(code string) (names []string) {
		for _, n := range whyNames(blankScript(code)) {
			names = append(names, n[strings.LastIndexByte(n, '.')+1:])
		}
		return names
	}
	want, have := last(inIts(of, was.Code)), last(inIts(assertsIn(is.Code), is.Code))
	if len(want) == 0 || slices.ContainsFunc(want, func(n string) bool { return slices.Contains(have, n) }) {
		return ""
	}
	return inlineCode(shortLine(of, 160))
}

// numbersIn are the numbers in a line or in code, from two on, in digits or in words.
func numbersIn(s string) (all []int) {
	for _, m := range numberInRe.FindAllStringSubmatch(strings.ToLower(s), -1) {
		n, err := strconv.Atoi(m[1])
		if err != nil {
			n = slices.Index(numberNames, m[1])%11 + 2
		}
		if n > 1 && !slices.Contains(all, n) {
			all = append(all, n)
		}
	}
	return all
}

var (
	numberNames = strings.Fields("two three four five six seven eight nine ten eleven twelve - third fourth fifth sixth seventh eighth ninth tenth eleventh twelfth")
	numberInRe  = regexp.MustCompile(`(?:^|[^\w$.:#])(\d{1,6}|two|three|four|five|six|seven|eight|nine|ten|eleven|twelve|third|fourth|fifth|sixth|seventh|eighth|ninth|tenth|eleventh|twelfth)\b(?:[^:.\d]|[:.](?:\D|$)|$)`)
)

// wantedRe is the function around a condition that a check waits for.
var wantedRe = regexp.MustCompile(`^(?:async\s*)?\(\s*\)\s*=>\s*(?:\(([\s\S]*)\n\)|([\s\S]*))$`)

const twinDropped = "But that no longer goes by %s, which is what had come out wrong, so nobody knows yet whether the page does it. Follow that in the code. Where the line asks for it and the person would never get it, it's the page's fault. Where they would, write the check anew with it in it. And where nobody asked for it, say CHECK and leave the block out: the one you wrote counts then."

// doubts has him look again at the checks that came out wrong. wrong are the ones where it's the work, with what he saw in
// them (Why). right are the ones that come out right after all, mostly once he had put right a mistake of his own (anew),
// and took those he takes back: neither says anything against the work.
func (t *twins) doubts(ctx context.Context, p twinPiece, once twinOnce, run twinTries, all []twinCheck, page bool) (wrong, right, took []twinCheck) {
	t.knows()
	var ask []twinCheck
	for _, c := range all { // one he has looked at before, or that came out right before Romulus changed something, needs no second look
		if why, had := t.sure[c.key()]; had || c.Broke {
			c.Why = why
			wrong = append(wrong, c)
		} else {
			ask = append(ask, c)
		}
	}
	say := func(prompt string, room int) (string, bool) {
		var b strings.Builder
		c, stop := context.WithCancel(ctx)
		defer stop()
		enough := false
		n, _, why := once(c, prompt, twinAtOnce, room, func(ev genEvent) {
			if ev.Type == "requeued" || ev.Type == "replay" {
				b.Reset()
			}
			from := max(0, b.Len()-40)
			b.WriteString(ev.Content)
			if page && writesPageRe.MatchString(b.String()[from:]) {
				enough = true
				stop()
			}
		})
		t.work.Tokens += n
		return b.String(), (why == "" || enough) && ctx.Err() == nil
	}
	for len(ask) > 0 {
		t.doing("doubts", "Remus is looking again at what came out wrong…")
		var rest []twinCheck // (while he's asked what he wants to see of the others)
		look := page && slices.ContainsFunc(ask, blind)
		if look {
			rest = slices.DeleteFunc(slices.Clone(ask), blind)
			ask = slices.DeleteFunc(ask, func(c twinCheck) bool { return !blind(c) })
		}
		prompt := doubtAsk(p, t.asked, ask, page, look)
		answer, ok := say(prompt, doubtRoom)
		given := verdictsIn(answer, ask, page)
		if see := valuesIn(answer); look && len(ask) == 1 && len(given) == 0 && see != nil && strings.Contains(answer, "`") {
			given[1] = verdict{see: see} // the names alone
		}
		if ok && !look && len(given) < len(ask) && strings.TrimSpace(answer) != "" {
			more, _ := say(prompt+doubtOnly+outBlock(answer, doubtRoom*3), 1_024)
			for n, v := range verdictsIn(more, ask, page) {
				if _, had := given[n]; !had {
					given[n] = v
				}
			}
		}
		if ctx.Err() != nil {
			return append(append(wrong, ask...), rest...), right, took
		}
		type piece struct { // one that runs once more: put right, or to see something in it
			name, code string
			anew       bool
		}
		var pieces []piece
		again := map[string]twinCheck{} // those as they were
		for i, c := range ask {
			v, had := given[i+1]
			if look && (!had || v.see == nil) { // he names nothing: on without
				c.looks++
				rest = append(rest, c)
				continue
			}
			switch {
			case c.fair != nil && (!had || v.see != nil && c.looks >= doubtLooks || !v.work && v.see == nil && (v.anew == "" || c.anew >= doubtRounds)):
				right = append(right, t.stays(c)) // he keeps to the one he had put right
				continue
			case had && v.see != nil && c.looks < doubtLooks:
				c.told = v.why
				c.looks++
				pieces, again[c.Name] = append(pieces, piece{c.Name, "\n\n" + seeing(c, v.see), false}), c
				log.Printf("twins: to see in a check: %s: %s", c.Name, shortLine(strings.Join(v.see, ", "), 300))
			case !had, v.work, v.see != nil: // (he didn't say: it goes on as it came)
				t.sure[c.key()], c.Why = v.why, v.why
				wrong = append(wrong, c)
			case v.anew != "" && c.anew < doubtRounds:
				if page && checkBodyRe.MatchString(v.anew) {
					v.anew = twinCheck{Name: c.Name, Code: v.anew}.written()
				}
				c.anew++
				pieces, again[c.Name] = append(pieces, piece{c.Name, "\n\n" + v.anew, true}), c
			default:
				t.off[c.Name] = true
				took = append(took, c)
			}
			if had && !v.work && v.see == nil {
				log.Printf("twins: a check was wrong itself: %s: %s", c.Name, shortLine(v.why, 300))
			}
		}
		if len(pieces) == 0 {
			if ask = rest; look {
				continue
			}
			break
		}
		t.doing("tries", "Trying those out once more…")
		tryThem := func(some []piece) ([]twinCheck, bool) {
			code, stays, names := t.checks, "", map[string]bool{}
			for _, p := range some {
				code += p.code
				if names[p.name] = true; p.anew {
					stays += p.code
				}
			}
			list, why := run(ctx, code, func(name string) bool { return names[name] || !t.known[name] }) // (what he put right may have another name)
			if why == "" {
				t.checks += stays // the last of a name is the one that counts
			}
			return list, why == ""
		}
		list, ok := tryThem(pieces)
		for i := range pieces { // one that can't be read takes all the others with it: one by one, then
			if !ok && len(pieces) > 1 && ctx.Err() == nil {
				one, _ := tryThem(pieces[i : i+1])
				list = append(list, one...)
			}
		}
		if ctx.Err() != nil {
			return append(append(wrong, ask...), rest...), right, took
		}
		ask = rest
		for _, c := range list {
			old, had := again[c.Name]
			if had && old.Code == c.Code { // the one it was: what he gave has another name
				continue
			}
			if !had { // which one that is
				for _, p := range pieces {
					if was, open := again[p.name]; open && p.anew && (old.Name == "" || strings.Contains(p.code, c.Name)) {
						old = was
					}
				}
				t.off[old.Name] = true
			}
			delete(again, old.Name)
			t.known[c.Name] = true
			if strings.Contains(c.Code, "T.look(see)") {
				c.Code = old.Code
			}
			c.anew, c.looks, c.fair, c.told = old.anew, old.looks, old.fair, old.told
			if by := byItself(p, old.Code, c.Code); by != "" && c.OK && page { // the one it was counts
				if old.note = by; old.InWay != "" {
					old.looks++ // (what happened he's told already)
				}
				t.checks += "\n\n" + old.written()
				if c.Name != old.Name {
					t.off[c.Name] = true
					delete(t.off, old.Name)
				}
				ask = append(ask, old)
				continue
			}
			if c.OK && page && old.fair == nil {
				if part := droppedPart(old, c); part != "" { // the one it was counts, until he has answered that
					log.Printf("twins: as he put it right, a check no longer looks at what was wrong: %s: %s", c.Name, part)
					is := c
					old.fair, old.note, old.looks = &is, fmt.Sprintf(twinDropped, part), max(old.looks, 1)
					t.checks += "\n\n" + old.written()
					if c.Name != old.Name {
						t.off[c.Name] = true
						delete(t.off, old.Name)
					}
					ask = append(ask, old)
					continue
				}
			}
			switch {
			case c.OK:
				c.fair = nil
				right = append(right, c)
			case c.Cant && c.fair != nil:
				right = append(right, t.stays(c))
			case c.Cant:
				t.off[c.Name] = true
				took = append(took, c)
			default:
				ask = append(ask, c)
			}
		}
		for _, p := range pieces { // what he gave for it can't be run
			if c, left := again[p.name]; left && c.fair != nil {
				right = append(right, t.stays(c))
			} else if left {
				t.off[p.name] = true
				took = append(took, c)
			}
		}
	}
	return wrong, right, took
}

// stays has the check that he had put right count again in the place of the one it had been (droppedPart).
func (t *twins) stays(c twinCheck) twinCheck {
	is := *c.fair
	t.checks += "\n\n" + is.written()
	if is.Name != c.Name {
		t.off[c.Name] = true
	}
	delete(t.off, is.Name)
	return is
}
