package main

// Edits instead of the whole page (Dec 3). Asked to fix a page or change one or two things
// in it, a model in a chat wrote the whole page again: on this Mac one "Ask it to fix that"
// took 34,238 tokens and about 15 minutes for a fix of two edits, and rewrote 68% of the
// page's lines on the way. The mend lab (kept locally, outside the repo) ran 15 fixes and small changes
// on five pages, both ways, on gemma4:e4b, a 12B and qwen3.8:27b. As edits in hydra_mend's
// form, put in by a forgiving applier, all or nothing, with the whole page asked for when
// they don't fit, the 27B passed 15 of 15 and the 12B 14 of 15, as many as whole pages did,
// at 10% and 4.5% of their output tokens.
//
// So a message that asks for a change to the page (Ask it to fix that, or Change it under
// a page) goes with an EditLine asking for edits, and the reply's edits go into the newest
// page the model was sent: whole lines first, then a unique piece of one line, then the
// same lines spaced differently, then line by line. An edit that matches more than one
// place, leaves lines out ("// ... rest unchanged"), or was cut off fits nowhere; so does
// the reply. Then the page stays as it was and the same message is asked again for the
// whole page. One that fits is shown as the model's words with the whole page, and played.
//
// Later turns send an edited reply as the model wrote it, with the page as it stands now
// after the newest message, and older copies of the page as a line saying so (the lab's
// S1b): sent the whole page as its reply, qwen3.8:27b answered the next request for edits
// with a whole page 5 times of 5; this way every model stayed on edits, at half the prompt.

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"log"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// pageEditAsk is the EditLine of a message answered with edits: the chat form of
// editFormat that the mend lab measured (its run.py's EDITS).
const pageEditAsk = `Don't write the page out again. Say in one short line what you changed, then give only edits, as many as you need, each exactly in this form:

<<<<<<< FIND
the exact lines to change, copied from the page, with their indentation
=======
the lines to put there instead
>>>>>>> END

To add lines, FIND the line they go after and put it back with them. If the lines you FIND appear more than once, include the lines around them to name the place you mean. Keep every line that doesn't need to change exactly as it is.`

// pageWholeAsk is its EditLine instead when edits weren't used: no page to put them in, they
// didn't fit it, so the whole page was asked for, or the message went to an engine or as a long
// task (wholePageLine).
const pageWholeAsk = "Send the whole page again, as one HTML file."

// pageHasIt goes before pageWholeAsk when all that a reply's edits asked for is on the page already: told only to send the
// page whole, a model sent it back as it was, 19,000 tokens long, and it broke as before (Dec 25).
const pageHasIt = "[Chimera: the change your edits ask for is on the page already, just as you wrote it. So what's still wrong has another cause.]"

// pageTypedAsk is the EditLine of a message typed as usual in a chat that shows its model its own
// edits and the page as it stands now: shown them, a model answers in their form (qwen3.8:27b, 5
// times of 5 in the lab), and a message typed as usual is for renames everywhere and bigger changes,
// which edits do badly. Its words aren't read to tell a change from a question, so it asks for the
// whole page only if the reply changes the page.
const pageTypedAsk = "If you change the page, send the whole page again, as one HTML file, not edits."

// beforeEditLine is a message as sent with a line put on it (the skills or docs it goes with) before
// the line on the page its message went with (edit, its EditLine), which stays last, as later
// turns send the message (chatHistoryPage).
func beforeEditLine(content, line, edit string) string {
	if el := "\n\n" + edit; edit != "" && strings.HasSuffix(content, el) {
		return withNotesLine(withNotesLine(strings.TrimSuffix(content, el), line), edit)
	}
	return withNotesLine(content, line)
}

// changeLine says whether an EditLine is one a change asked for to the page went with: asking for
// edits, or for the whole page when they weren't used. A message typed as usual (pageTypedAsk)
// stays one, written again or changed.
func changeLine(l string) bool { return l == pageEditAsk || l == pageWholeAsk }

// editsInstead says whether a reply gives edits and no page, or none but one for another file
// than the page they'd go into (under label): a line of an edit's marker in any form (editLineRe).
// To a message that didn't ask for edits, they go into the page as it stands now all the same
// (GenManager.run), as Change it's do, or the whole page is asked for when they can't be read.
// Edits in <<<<<<< SEARCH form were kept as written, with no page and nothing said; and edits
// beside a new about.html were left out, the next change going into that page. A reply that's only
// Chimera's line for an older copy of the page (onlyPageGone) counts as one too.
func editsInstead(content, label string) bool {
	if onlyPageGone(content) { // no page either: the whole page is asked for
		return true
	}
	if !editLineRe.MatchString(content) {
		return false
	}
	_, page := pageInReply(content)
	return !page || otherFile(pageLabel(content), label)
}

// wholePageLine is the EditLine of a message asking for a change to the page that isn't answered
// with edits: Ask it to fix that's (whose words leave the whole page to Chimera to ask for, "Fix
// that."), or another change (change: Change it, or one answered again). That's when no page is
// sent to put edits in, and always for an engine or a long task: their replies aren't put into
// the page. Only a chat model was sent the line, so an engine or a long task asked to fix a page
// was asked for no page at all (the review, Dec 3). "" for any other message, and for a fix whose
// own words ask for the whole page (fixAsksWholePage).
func wholePageLine(text string, change bool) string {
	if (change || asksForFix(text)) && !fixAsksWholePage(text) {
		return pageWholeAsk
	}
	return ""
}

// pageNowHead goes before the page as it stands now, after the newest message, when only
// an edited reply holds it; pageGone and pageGoneLater stand for an older copy of it.
const (
	pageNowHead   = "The page as it stands now, with your earlier edits applied:"
	pageGone      = "[Chimera: an earlier version of the page was here. The page as it stands now is in the newest message.]"
	pageGoneLater = "[Chimera: an earlier version of the page was here. The page as it stands now is further down.]"
)

// pageEdit is one edit of a page: lines to FIND and what goes there instead, or AFTER
// lines that stay, what goes after them.
type pageEdit struct {
	Find, Replace string
	After         bool
}

var (
	// an edit: its opening marker, FIND or AFTER, what it finds, what goes there, its END marker
	pageEditRe = regexp.MustCompile(`(?ms)^[ \t]*(<{5,}[ \t]*(?i:(FIND|AFTER))\b)[^\n]*\n(.*?)^[ \t]*={5,}[ \t]*\n(.*?)^[ \t]*(>{5,}[ \t]*(?i:END)\b)[^\n]*`)
	// a line an edit is made of; an edit with one inside it ran into the next
	pageMarkRe = regexp.MustCompile(`(?m)^[ \t]*(?:<{5,}[ \t]*(?i:FIND|AFTER)\b|={5,}[ \t]*$|>{5,}[ \t]*(?i:END)\b)`)
	pageOpenRe = regexp.MustCompile(`(?m)^[ \t]*<{5,}[ \t]*(?i:FIND|AFTER)\b`)
	// an edit's opening or end marker anywhere, also where it isn't read: after other text on
	// its line ("1. <<<<<<< FIND"), in a quote, or as SEARCH and REPLACE
	pageMarkAnyRe = regexp.MustCompile(`(?i)<{5,}[ \t]*(?:FIND|AFTER|SEARCH|REPLACE)\b|>{5,}[ \t]*(?:END|REPLACE)\b`)
	// a line that begins with a marker of an edit in another form: other words ("<<<<<<< HEAD",
	// ">>>>>>> UPDATED") or fewer brackets ("<<<< FIND")
	pageMarkLineRe = regexp.MustCompile(`(?m)^[ \t]*((?:<{4,}|>{4,})[ \t]*[A-Za-z0-9])`)
	// what makes a code block edits rather than a page
	editMarksRe = regexp.MustCompile(`(?m)^[ \t]*(?:<{5,}[ \t]*(?i:FIND|AFTER)\b|>{5,}[ \t]*(?i:END)\b)`)
	// a line opening or ending an edit in any form, also numbered or in a list or a quote (pageApart)
	editOpenRe  = regexp.MustCompile(`^[ \t]*(?:(?:\d+[.)]|[-*+>])[ \t]*)*<{4,}[ \t]*[A-Za-z0-9]`)
	editCloseRe = regexp.MustCompile(`^[ \t]*(?:(?:\d+[.)]|[-*+>])[ \t]*)*>{4,}[ \t]*[A-Za-z0-9]`)
	// a line of an edit's marker in any form, also numbered, in a list or a quote ("> <<<<<<< FIND"),
	// with other words ("<<<<<<< SEARCH", ">>>>>>> UPDATED") or fewer brackets
	editLineRe = regexp.MustCompile(`(?m)^[ \t]*(?:(?:\d+[.)]|[-*+>])[ \t]*)*(?:<{4,}|>{4,})[ \t]*[A-Za-z0-9]`)
)

// parsePageEdits reads a reply's edits. All of them have to be whole to be used, so it
// says why not when one isn't: one that stopped (a reply cut off), ran into the next, has
// nothing to find, adds a line of backticks (which would end its block in the chat), or
// can't be read, which would leave it out while the others went in. A repeated edit counts
// once.
func parsePageEdits(reply string) ([]pageEdit, string) {
	reply = evenMarks(strings.ReplaceAll(reply, "\r\n", "\n"))
	ms := pageEditRe.FindAllStringSubmatchIndex(reply, -1)
	var out []pageEdit
	read := map[int]bool{} // where the markers of the edits read begin, and their ======= lines
	for _, m := range ms {
		find, repl := reply[m[6]:m[7]], reply[m[8]:m[9]]
		read[m[2]], read[m[7]], read[m[10]] = true, true, true
		e := pageEdit{Find: unfence(strings.TrimSuffix(find, "\n")), Replace: unfence(strings.TrimSuffix(repl, "\n")), After: strings.EqualFold(reply[m[4]:m[5]], "AFTER")}
		switch {
		case pageMarkRe.MatchString(find) || pageMarkRe.MatchString(repl):
			return nil, "one of its edits runs into the next: a line of its markers is missing"
		case strings.TrimSpace(e.Find) == "":
			return nil, "one of its edits has nothing to FIND"
		case fenceLines(e.Find) != fenceLines(e.Replace):
			return nil, "one of its edits adds or takes out a line of backticks"
		}
		if !slices.Contains(out, e) {
			out = append(out, e)
		}
	}
	unread := unreadMark(reply, read)
	if len(pageOpenRe.FindAllStringIndex(reply, -1)) > len(ms) {
		if !pageSplitRe.MatchString(reply) { // qwen3.8:27b once gave each edit as two FIND blocks, before and after
			return nil, "its edits have no ======= line between the lines they find and the new ones"
		}
		if unread == "" {
			return nil, "its last edit isn't finished"
		}
	}
	if unread != "" {
		return nil, "one of its edits isn't in the form asked for: " + inlineCode(clipped(unread))
	}
	return out, ""
}

// unreadMark is the line of a marker in a reply that no edit read, if there is one: FIND, AFTER,
// SEARCH, REPLACE or END after other text on its line, a line that begins with a marker of
// another form, or a line of ======= of its own. Beside edits that were read, such a block
// went missing while they went in. An opening marker at the start of its line doesn't count, nor
// the ======= after it: that's an edit that isn't finished, which parsePageEdits names as such.
// Nor do words naming the form in a sentence ("I used one <<<<<<< FIND block per change"), or
// what a page written whole in the reply holds.
func unreadMark(reply string, read map[int]bool) string {
	var at []int
	for _, m := range pageMarkAnyRe.FindAllStringIndex(reply, -1) {
		at = append(at, m[0])
	}
	for _, m := range pageMarkLineRe.FindAllStringSubmatchIndex(reply, -1) {
		at = append(at, m[2])
	}
	opens := pageOpenRe.FindAllStringIndex(reply, -1)
	for i, o := range opens { // an opener no edit read, and its =======, are an edit not finished
		if !read[strings.IndexByte(reply[o[0]:], '<')+o[0]] {
			next := len(reply)
			if i+1 < len(opens) {
				next = opens[i+1][0]
			}
			if s := pageSplitRe.FindStringIndex(reply[o[1]:next]); s != nil {
				read[o[1]+s[0]] = true
			}
		}
	}
	for _, m := range pageSplitRe.FindAllStringIndex(reply, -1) {
		at = append(at, m[0])
	}
	slices.Sort(at)
	_, pageFrom, pageTo, page := pageBlock(reply)
	for _, a := range slices.Compact(at) {
		from := strings.LastIndexByte(reply[:a], '\n') + 1
		line := reply[from:]
		if i := strings.IndexByte(line, '\n'); i >= 0 {
			line = line[:i]
		}
		mark := pageMarkAnyRe.FindStringIndex(reply[a : from+len(line)])
		switch {
		case read[a] || page && a >= pageFrom && a < pageTo:
			continue
		case pageOpenRe.MatchString(reply[from:from+len(line)]) && strings.TrimSpace(reply[from:a]) == "":
			continue // an edit that isn't finished
		case mark != nil && strings.TrimSpace(reply[from:a]) != "" && strings.IndexFunc(reply[a+mark[1]:from+len(line)], unicode.IsLetter) >= 0:
			continue // words naming the form
		}
		return strings.TrimSpace(line)
	}
	return ""
}

var pageSplitRe = regexp.MustCompile(`(?m)^[ \t]*={5,}[ \t]*$`)

// pageEdited is what a reply's edits made of a page: the page with all of them in, or as it
// was when any of them fits nowhere (Misses says why each).
type pageEdited struct {
	Page    string
	Applied int      // edits put in
	Same    int      // edits that change nothing, passed over
	There   int      // edits whose change the page had already, passed over too
	Eased   int      // of Applied, those found by a forgiving step
	Misses  []string // why each edit that didn't go in didn't
	Removed []string // words on the page the edits took off it, in the page's order
}

// editPage puts edits into a page, in order, all or none.
func editPage(page string, edits []pageEdit) pageEdited {
	text := strings.ReplaceAll(page, "\r\n", "\n")
	r := pageEdited{Page: page}
	for i, e := range edits {
		next, how, miss := placeEdit(text, e)
		switch {
		case miss != "":
			if len(edits) > 1 {
				miss = fmt.Sprintf("edit %d: %s", i+1, miss)
			}
			r.Misses = append(r.Misses, miss)
		case how == "same":
			r.Same++
		case how == "there":
			r.There++
		default:
			text = next
			r.Applied++
			if how != "lines" {
				r.Eased++
			}
		}
	}
	if len(r.Misses) > 0 || r.Applied == 0 {
		return r
	}
	if endsTooMany(text) > max(endsTooMany(page), 0) {
		for i, e := range edits { // one it put right itself, further down in its reply
			adds := linesNotIn(strings.Split(e.Replace, "\n"), append(strings.Split(e.Find, "\n"), "</script>"))
			if len(adds) == 0 || !slices.ContainsFunc(edits[i+1:], func(o pageEdit) bool { return len(linesNotIn(adds, strings.Split(o.Replace, "\n"))) == 0 }) {
				continue
			}
			if again := editPage(page, slices.Delete(slices.Clone(edits), i, i+1)); len(again.Misses) == 0 && again.Applied > 0 {
				return again
			}
		}
		r.Misses = append(r.Misses, "with them the page's script would end in its middle")
		return r
	}
	r.Page = text
	r.Removed = wordsGone(page, text)
	return r
}

var scriptEdgeRe = regexp.MustCompile(`(?i)<(/?)script\b`)

// endsTooMany is how many more </script> a page has than <script>. One too many ends a script in its middle, and the rest of
// its code stands on the page as words, with no error to tell of it. A small model put three lines "right before </body>"
// behind animate(), closing the script there first, saw it, and gave the right edit after it (Dec 26 2026).
func endsTooMany(page string) (n int) {
	for _, m := range scriptEdgeRe.FindAllStringSubmatch(page, -1) {
		if m[1] == "" {
			n--
		} else {
			n++
		}
	}
	return n
}

// pieceMin is the shortest piece of a line an edit may find on its own: the lab's forgiving
// applier took 12 characters, found once.
const pieceMin = 12

// placeEdit puts one edit into the page: how it was found ("lines", "piece", "spacing",
// "line by line", "around it", "between"; "same" for an edit that changes nothing, "there" for one whose
// change is made already), or why it fits nowhere.
func placeEdit(text string, e pageEdit) (string, string, string) {
	find := blankTrimmed(strings.Split(e.Find, "\n"))
	repl := blankTrimmed(strings.Split(e.Replace, "\n"))
	if len(find) == 0 {
		return text, "", "it has nothing to find"
	}
	// AFTER's new lines that begin with the lines it found are FIND's habit of putting them back:
	// the 12B did that once in five uses, and the card it found came out twice (Dec 3).
	if e.After && len(repl) > len(find) && sameLines(repl[:len(find)], find) {
		repl = repl[len(find):]
	}
	if e.After && len(repl) == 0 || !e.After && sameLines(find, repl) {
		return text, "same", ""
	}
	if l := elidedIn(repl, find, e.After); l != "" {
		return text, "", "its new lines leave some out (" + inlineCode(clipped(l)) + "), and only the lines an edit gives go in"
	}
	lines := strings.Split(text, "\n")
	// 1. Whole lines, as hydra_mend finds them: without the spaces at their ends, then
	// without their indent. Only one place: a page repeats lines like </div> and }.
	hits := findLines(lines, find, strings.TrimRight)
	if len(hits) == 0 {
		hits = findLines(lines, find, strings.Trim)
	}
	if len(hits) == 1 && len(find) == 1 { // a line of its own here can be part of a longer line there
		hits = append(hits, inLongerLines(lines, find[0], strings.TrimSpace)...)
		slices.Sort(hits)
	}
	if len(hits) > 1 {
		return text, "", manyPlaces(hits)
	}
	if len(hits) == 1 {
		return putLines(lines, hits[0], find, repl, e.After), "lines", ""
	}
	// 2. A piece of one line: style and app templates put several elements on one line, and
	// 12 of the 13 edits the 12B and 27B missed in the lab had copied part of a long one. A
	// piece in several places is refused here: a line spaced differently doesn't name one.
	if len(find) == 1 {
		f := strings.TrimSpace(find[0])
		switch at, n := pieceAt(text, f); {
		case n == 1:
			// The rest of the page line goes on after the new text: a comment at its end would take
			// it in ("drawMoon(); // moved" before " drawHUD();"), and the page lost it, with
			// nothing thrown for the play to see (Dec 4).
			if rest := restOfLine(text, at+len(f)); rest != "" && len(repl) > 0 && endsInComment(repl[len(repl)-1]) {
				return text, "", "its new text ends in a comment, which would comment out the rest of its line (" + inlineCode(clipped(rest)) + ")"
			}
			return putPiece(text, at, f, repl, e.After), "piece", ""
		case n > 1:
			return text, "", fmt.Sprintf("%s is on the page %d times: copy more of its line to name the place", inlineCode(clipped(f)), n)
		}
	}
	// 3. The same lines spaced differently (<h1 > for <h1>, a run of spaces for one), one place
	// only here too: a line of its own spaced so can be part of a longer line spaced so.
	for _, norm := range []func(string) string{evenSpaces, noSpace} {
		at := blockHits(lines, find, norm)
		if len(at) == 1 && len(find) == 1 {
			at = append(at, inLongerLines(lines, find[0], norm)...)
			slices.Sort(at)
		}
		if len(at) > 1 {
			return text, "", manyPlaces(at)
		}
		if len(at) == 1 {
			return putLines(lines, at[0], find, repl, e.After), "spacing", ""
		}
	}
	// 4. Line by line, when its lines are on the page but not together: as many new lines as
	// found ones, and each that changes stands once on the page.
	if !e.After && len(find) == len(repl) {
		if out, ok := lineByLine(text, find, repl); ok {
			return out, "line by line", ""
		}
	}
	// 5. A change that's made already, or one that goes in around a line it left out or has wrong.
	if madeAlready(lines, repl) {
		return text, "there", ""
	}
	if e.After {
		repl = slices.Concat(find, repl)
	}
	if out, ok := carried(lines, find, repl); ok {
		return out, "around it", ""
	}
	if out, ok := putBetween(lines, find, repl); ok {
		return out, "between", ""
	}
	return text, "", notOnPage(lines, find)
}

// putLines puts an edit's new lines in place of the lines it found at at (or after them),
// moved to the indent they really have. Lines taken out leave no blank line behind, nor
// two blank lines meeting where they were.
func putLines(lines []string, at int, find, repl []string, after bool) string {
	got := lines[at : at+len(find)]
	end := at + len(find)
	var out []string
	switch {
	case after:
		out = slices.Concat(lines[:end], reindented(repl, find, got), lines[end:])
	case len(repl) == 0:
		head, rest := lines[:at], lines[end:]
		if len(head) > 0 && len(rest) > 0 && strings.TrimSpace(head[len(head)-1]) == "" && strings.TrimSpace(rest[0]) == "" {
			rest = rest[1:]
		}
		out = slices.Concat(head, rest)
	default:
		out = slices.Concat(lines[:at], reindented(repl, find, got), lines[end:])
	}
	return strings.Join(out, "\n")
}

// pieceAt is where a piece of a line stands on the page, and how many times it does. A
// piece shorter than pieceMin isn't looked for, and one that begins or ends inside a name
// (COLOURS.hazard in MYCOLOURS.hazard) doesn't count.
func pieceAt(text, f string) (int, int) {
	if len(f) < pieceMin {
		return -1, 0
	}
	return piecesAt(text, f)
}

// piecesAt is pieceAt for a piece of any length.
func piecesAt(text, f string) (int, int) {
	if f == "" || strings.Contains(f, "\n") {
		return -1, 0
	}
	at, n := -1, 0
	for from := 0; ; {
		i := strings.Index(text[from:], f)
		if i < 0 {
			break
		}
		i += from
		from = i + 1
		if nameRune(f[0]) && i > 0 && nameRune(text[i-1]) || nameRune(f[len(f)-1]) && i+len(f) < len(text) && nameRune(text[i+len(f)]) {
			continue
		}
		if n == 0 {
			at = i
		}
		n++
	}
	return at, n
}

func nameRune(b byte) bool {
	return b == '_' || b == '$' || b >= '0' && b <= '9' || b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z'
}

// inLongerLines is the lines a line of text stands in as a piece of a longer one, as pieceAt
// finds pieces, whatever its length, both compared by norm (strings.TrimSpace, or evenSpaces and
// noSpace for lines spaced differently): a FIND that's a line of its own in one place and part of a
// line in another matches twice, and nothing in it says which it means. "lives = 3;", too short to
// be found as a piece, went in at its line in reset() while die() held it too; spaced differently
// ("lives  =  3;", "lives=3;"), it still did (Dec 4).
func inLongerLines(lines []string, f string, norm func(string) string) []int {
	f = norm(f)
	var at []int
	for i, l := range lines {
		if l = norm(l); l != f {
			if _, n := piecesAt(l, f); n > 0 {
				at = append(at, i)
			}
		}
	}
	return at
}

// putPiece puts an edit's new text in place of the piece found at at, or after it. A line
// that's left with nothing on it goes.
func putPiece(text string, at int, f string, repl []string, after bool) string {
	end := at + len(f)
	if after {
		return text[:end] + "\n" + strings.Join(repl, "\n") + text[end:]
	}
	out := text[:at] + strings.TrimSpace(strings.Join(repl, "\n")) + text[end:]
	if len(repl) == 0 {
		ls := strings.LastIndex(out[:at], "\n") + 1
		le := strings.IndexByte(out[at:], '\n')
		if le < 0 {
			le = len(out) - at
		}
		if strings.TrimSpace(out[ls:at+le]) == "" {
			switch {
			case at+le < len(out):
				out = out[:ls] + out[at+le+1:]
			case ls > 0:
				out = out[:ls-1]
			default:
				out = ""
			}
		}
	}
	return out
}

// lineCommentRe is a comment to the end of the line: // where it isn't part of a URL ("https://")
// or right after a quote.
var lineCommentRe = regexp.MustCompile("(?:^|[^:/\"'`\\\\])//")

// endsInComment says whether a line ends in a comment that runs to the end of its line, which
// would take in whatever came after it there: "// gold", "drawMoon(); // moved", or a /* or <!--
// that isn't closed.
func endsInComment(l string) bool {
	if lineCommentRe.MatchString(l) {
		return true
	}
	if i := strings.LastIndex(l, "/*"); i >= 0 && !strings.Contains(l[i:], "*/") {
		return true
	}
	i := strings.LastIndex(l, "<!--")
	return i >= 0 && !strings.Contains(l[i:], "-->")
}

// restOfLine is what follows at on its line, trimmed.
func restOfLine(text string, at int) string {
	rest := text[at:]
	if i := strings.IndexByte(rest, '\n'); i >= 0 {
		rest = rest[:i]
	}
	return strings.TrimSpace(rest)
}

// blockHits is where find's lines stand together on the page, compared by norm. Places
// don't overlap.
func blockHits(lines, find []string, norm func(string) string) []int {
	var hits []int
	for i := 0; i+len(find) <= len(lines); i++ {
		same := true
		for j := range find {
			if norm(lines[i+j]) != norm(find[j]) {
				same = false
				break
			}
		}
		if same {
			hits = append(hits, i)
			i += len(find) - 1
		}
	}
	return hits
}

// lineByLine changes each line of find that its new line changes, where that line stands
// once on the page, whole or as a piece of a longer one; false when one doesn't.
func lineByLine(text string, find, repl []string) (string, bool) {
	out, changed := text, 0
	for i := range find {
		f, r := strings.TrimSpace(find[i]), strings.TrimSpace(repl[i])
		if f == r {
			continue
		}
		lines := strings.Split(out, "\n")
		at, norm := onceOn(lines, find[i])
		if at >= 0 && len(inLongerLines(lines, f, norm)) > 0 {
			return text, false // a line of its own, and part of another
		}
		if at >= 0 {
			ind := lines[at][:len(lines[at])-len(strings.TrimLeft(lines[at], " \t"))]
			if r == "" {
				ind = ""
			}
			lines[at] = ind + r
			out = strings.Join(lines, "\n")
		} else if at, n := pieceAt(out, f); n == 1 {
			out = out[:at] + r + out[at+len(f):]
		} else {
			return text, false
		}
		changed++
	}
	return out, changed > 0
}

// onceOn is where a line stands on the page, if it stands there once: trimmed, then with
// its spaces evened out, then with none; and how it was found.
func onceOn(lines []string, l string) (int, func(string) string) {
	for _, norm := range []func(string) string{strings.TrimSpace, evenSpaces, noSpace} {
		want := norm(l)
		if want == "" {
			return -1, nil
		}
		at, n := -1, 0
		for i, x := range lines {
			if norm(x) == want {
				at, n = i, n+1
			}
		}
		switch {
		case n == 1:
			return at, norm
		case n > 1:
			return -1, nil
		}
	}
	return -1, nil
}

func evenSpaces(s string) string { return strings.Join(strings.Fields(s), " ") }

// noSpace is a line with no spaces at all: small models put them in tags (<h1 >).
func noSpace(s string) string { return strings.Join(strings.Fields(s), "") }

// blankTrimmed is lines without the blank ones at either end.
func blankTrimmed(lines []string) []string {
	for len(lines) > 0 && strings.TrimSpace(lines[0]) == "" {
		lines = lines[1:]
	}
	for len(lines) > 0 && strings.TrimSpace(lines[len(lines)-1]) == "" {
		lines = lines[:len(lines)-1]
	}
	return lines
}

func sameLines(a, b []string) bool {
	return slices.EqualFunc(a, b, func(x, y string) bool { return strings.TrimSpace(x) == strings.TrimSpace(y) })
}

// manyPlaces says an edit found several places, at these lines.
func manyPlaces(hits []int) string {
	var at []string
	for i, h := range hits {
		if i == 4 {
			at = append(at, "…")
			break
		}
		at = append(at, fmt.Sprint(h+1))
	}
	return fmt.Sprintf("what it finds is on the page in %d places (lines %s): include a line around it that names the place", len(hits), strings.Join(at, ", "))
}

// notOnPage says why an edit found nothing, in words a model could act on: a line of it
// that isn't on the page (with the line most like it), or lines that are, but not together.
func notOnPage(lines, find []string) string {
	var apart []string
	for _, f := range find {
		t := strings.TrimSpace(f)
		if t == "" {
			continue
		}
		at := slices.IndexFunc(lines, func(x string) bool { return strings.TrimSpace(x) == t })
		if in := slices.IndexFunc(lines, func(x string) bool { return strings.Contains(x, t) }); at < 0 && in >= 0 && len(find) == 1 {
			return fmt.Sprintf("%s is only part of line %d: copy the whole line", inlineCode(clipped(t)), in+1)
		}
		if at < 0 && !strings.Contains(strings.Join(lines, "\n"), t) {
			msg := inlineCode(clipped(t)) + " isn't on the page"
			near, best := -1, 0
			for i, x := range lines {
				if s := sharedStart(noSpace(x), noSpace(t)); s > best {
					near, best = i, s
				}
			}
			if best > 10 {
				msg += fmt.Sprintf("; line %d is %s", near+1, inlineCode(clipped(strings.TrimSpace(lines[near]))))
			}
			return msg
		}
		if at >= 0 {
			apart = append(apart, fmt.Sprint(at+1))
		}
	}
	if len(apart) > 1 {
		return "its lines are on the page, but not together in that order (lines " + strings.Join(apart, ", ") + ")"
	}
	return "what it finds isn't on the page as it gives it"
}

func sharedStart(a, b string) int {
	n := 0
	for n < len(a) && n < len(b) && a[n] == b[n] {
		n++
	}
	return n
}

func clipped(s string) string {
	if r := []rune(s); len(r) > 100 {
		return string(r[:100]) + "…"
	}
	return s
}

var (
	// comment marks around a line, taken off to see what it says
	commentEndsRe = regexp.MustCompile(`^(?:<!--|\{?/\*+|//+|#+|\*+)\s*|\s*(?:-->|\*+/\}?)$`)
	// a comment after a line's text ("... // rest of draw", "... <!-- rest -->")
	commentAfterRe = regexp.MustCompile(`\s*(?://|/\*|<!--).*$`)
	// dots: three or more, an ellipsis, or ". . ."
	dotsRe      = regexp.MustCompile(`\.{3,}|…|\.(?:\s\.){2,}`)
	dotsFirstRe = regexp.MustCompile(`^[\[(]?\s*(?:\.{3,}|…|\.(?:\s\.){2,})`)
	dotsLastRe  = regexp.MustCompile(`(?:\.{3,}|…)\s*[\])]?$`)
	// a comment that is code: commented-out markup, a CSS rule, a statement
	codeLikeRe = regexp.MustCompile(`[{}]|[^=!<>]=[^=]|\w\.\w+\(|\w\([^)]*\)\s*;|;\s*$|</?[a-zA-Z!][^>]*>`)
	// words in angle brackets or braces, which aren't code: "<existing code>", "{existing code}"
	bracketedRe = regexp.MustCompile(`^[<{]\s*(\pL[\pL\pN\s'/-]*?)\s*[>}]$`)
	// a line of script spreading a value ("...defaults,", "...rest.slice(1)"), and a line before it
	// that opens a list, a call or an object, or goes on one: a spread stands nowhere else
	spreadRe = regexp.MustCompile(`^\.{3}[\w$(\[{]`)
	inListRe = regexp.MustCompile(`(?:[\[(,]|(?:[=:(\[,?]|\breturn|\byield)\s*\{)$`)
)

// What a comment standing for lines left out says, read word by word (sayingWords). Its parts:
// what it says of them (phStatus, after "is", "stays"...: phST), what it calls them (phStruct:
// code, not the ship or the score), and how (phQual).
const (
	phStatus = `(?:unchanged|untouched|unmodified|intact|identical|the same|same|as is|as-is|as before|as above|as they are|as they were|as it is|as it was|omitted|omitted for brevity|for brevity|elided|skipped|snipped|not shown|here|from before|from above|above|below|preserved|kept)`
	phST     = `(?:(?:(?:is|are|was|were|stays?|remains?|goes|go|continues?|left|kept|exactly)\s+)*` + phStatus + `|(?:stays?|remains?|continues?|follows?)(?:\s+below)?)`
	phQual   = `(?:existing|remaining|other|others|original|previous|old|unchanged|untouched|unmodified|same|more|your)`
	phStruct = `(?:code|logic|implementations?|functions?|methods?|handlers?|helpers?|markup|html|css|styles?|scripts?|lines?|file|body|contents?|parts?|sections?|blocks?|cards?|items?|elements?|entries|entry|rows?|calls?|definitions?|declarations?|properties|property|rules?|stuff|bits|setup|statements?)`
	phDet    = `(?:the|your|its|my|our|these|those|this|that|all|any)`
	// "existing drawing code", "the two existing cards", "other draw calls"
	phQualStruct = `(?:(?:keep|leave|put|insert|add|paste|place|and|plus)\s+)?(?:` + phDet + `\s+)*(?:(?:\d+(?:-\d+)?|first|last|two|three|four|both|and)\s+)*` + phQual + `\s+(?:\S+\s+){0,2}?` + phStruct
)

var (
	// a comment that, as a whole, stands for lines left out: in an edit that drops lines it finds
	// but gives as many new ones, only one that can mean nothing else
	leftOutRe = regexp.MustCompile(`^(?:` +
		// "unchanged", "no changes below", "same as above", "etc.", "keep everything else the same"
		`(?:(?:keep|leave)\s+(?:the\s+)?)?(?:unchanged|untouched|unmodified|no changes?(?:\s+(?:below|here|needed|after this))?|nothing(?:\s+else)?\s+changes|same as (?:above|before|earlier|the original)|as (?:above|before)|etc|and so on|snip|snipped|truncated|omitted|omitted for brevity|for brevity|all the rest|all else|everything else)(?:\s+` + phST + `)?` +
		// "rest of the code", "the rest of the function stays the same", "remainder of function"; not
		// "the rest of the HUD reads this"
		`|(?:(?:keep|leave|and|plus)\s+)?(?:(?:all\s+)?the\s+)?(?:rest|remainder)\s+of\s+(?:\S+\s+){0,2}?\S+(?:\s+` + phST + `)?` +
		// "rest unchanged", "the rest stays the same", "leave the rest as is"; not "rest timer"
		`|(?:(?:keep|leave)\s+)?(?:the\s+)?(?:rest|remainder)\s+` + phST +
		// "existing drawing code", "your code here", "the two existing cards go here", "other draw
		// calls", "existing code for drawing the ship"; not "other enemies move faster", "existing
		// listeners are removed first" or "original code used COLOURS, which isn't defined"
		`|` + phQualStruct + `(?:\s+` + phST + `|\s+(?:for|to)\s+.*)?` +
		// "code unchanged", "the draw function is unchanged", "lines 50-80 unchanged", "first two cards
		// unchanged"; not "speed stays the same" or "the ship goes here"
		`|(?:` + phDet + `\s+)?(?:\S+\s+){0,2}?` + phStruct + `(?:\s+(?:\d+(?:-\d+)?|and))*\s+` + phST +
		// "draw as before"; not "as before, wrap around the edges"
		`|(?:\S+\s+){0,2}as before` +
		`)$`)
	// a comment with dots at its end that says lines are still there ("// draw the rest ..."); not
	// "// Keep the previous score..."
	dotsLastWordRe = regexp.MustCompile(`\b(?:existing|remaining|remainder|rest|others?|unchanged|untouched|same|omitted|etc|so on|everything else)\b`)
	// a word of one, in an edit that leaves lines out with nothing in their place
	placeholderWordRe = regexp.MustCompile(`\b(?:existing|remaining|remainder|rest|other|others|original|previous|old|unchanged|untouched|unmodified|same|more|omitted|brevity|etc|snip|snipped|truncated|elided|skipped|everything else|all else|before|as is|here|above|below|continues?|remains?|stays?|intact|preserved|so on|kept|keep|still|as they are|as they were)\b`)
	// the words the guard's first version (651ff7d) read as standing for lines left out, anywhere in
	// a comment or in dotted text
	firstElidedRe = regexp.MustCompile(`(?i)(?:\.{3}|…).*\b(?:rest|remaining|unchanged|same|existing|other|others|omitted|previous|before|etc)\b|\b(?:rest|remaining|unchanged|existing|other|others|omitted|previous)\b.*(?:\.{3}|…)|\b(?:unchanged|stays the same|remains? the same|as before|omitted for brevity|existing code|everything else|all the rest|and so on|rest of the (?:code|page|file|script|styles?|css|markup|html|lines|function))\b`)
	// more such words, which it let through: "// draw the rest", "// put the rest of your drawing
	// code here", "// nothing below changes", "// everything after this is the same", "// as in the
	// original"; not "// The rest of the HUD is drawn below", "// Draw the ship on top of the rest",
	// "// the rest of the logic is in update()" or "// The speed is the same"
	moreElidedRe = regexp.MustCompile(`(?i)(?:^|\b(?:keep|and|draw|then|do|plus|with|leave|all|copy|paste|insert|put|add)\s+)the rest(?:\s+(?:unchanged|as is|as before|stays?|remains?|goes here|here|below|follows|too))?[\s.!)]*$` +
		`|\bthe rest of (?:the |your |this |my )?(?:\S+\s+)?(?:code|functions?|file|page|lines|calls|script|markup|html|css|styles?|logic|drawing)(?:\s+(?:here|below|unchanged|as is|as before|stays?|remains?|goes here|is unchanged|is the same|stays the same))?[\s.!)]*$` +
		`|\b(?:everything|all|the rest|rest|others?|code|lines?|this)\b[^.;]*\b(?:is|are) the same\b` +
		`|\bnothing else (?:changes|changed|is changed|needs? (?:to )?change)\b|\bnothing below\b|\bbelow this line\b|\bkeep everything below\b` +
		`|\bidentical to before\b|^(?:\S+\s+){0,2}as in the original[\s.!)]*$|\bsame as (?:the )?original[\s.!)]*$|\bno other changes\b`)
	// a comment that is only such a word: "// same", "// as is", "// ditto"
	elidedWordRe = regexp.MustCompile(`^(?:the )?(?:same|identical|as[ -]is|ditto|existing|unchanged)$`)
	// words saying lines are still there, in a comment naming lines an edit left out: "// existing
	// ship and star drawing", "// draw the ship, the stars, etc."; not "// draw remaining stars"
	stillNamedRe = regexp.MustCompile(`\b(?:existing|etc)\b`)
	// "rest" in a thing's own name says nothing of lines: "the rest sphere is only a safety net",
	// "their rest positions". It cost a koi pond its last repair (Dec 25).
	restNameRe = regexp.MustCompile(`(?i)\brest[ -](?:pose|positions?|lengths?|shape|sphere|angles?|states?|height|width|offsets?|rotations?|orientation|transforms?|matrix|matrices|quaternions?|frame|radius|scale|curvature|curve|bounds|volume|density|distance|spacing|timer|time|level|mode|period|mass|energy|api|endpoint)\b`)
	// words saying why lines went: what they did is done in another place. A small model took out the second of two sounds
	// for one step with "(steps handled above)", and lost all of its repair by it (Dec 26). Not for lines that give a name
	// to something (cut.names): "helpers defined above" may as well stand for the helpers.
	doneElsewhereRe = regexp.MustCompile(`\b(?:as\s+)?(?:handled|done|covered|dealt with|taken care of|moved|merged|folded|played|counted|checked|drawn|called|created|declared|defined|set)\s+(?:already\s+|once\s+|only\s+)*(?:above|below)\b|\balready\s+(?:above|below)\b`)
	// what a comment says of a case it's about: "if anything still refuses to merge, hand back the biggest piece" describes
	// the code beside it. For that "still" a right repair of a brass clock was turned down, and three minutes went into
	// writing the page again (Dec 26). What comes after the clause counts as before.
	conditionRe = regexp.MustCompile(`(?i)\b(?:if|when|whenever|unless|in case)\b[^,;:.()]*`)
	// a line of script that gives a name to something, which a page can do only once
	declaresRe = regexp.MustCompile(`^(?:export\s+)?(?:const|let|class|function\*?|async\s+function)\s+[\w$\[{]`)
)

// elidedIn is a line of an edit's new lines that stands for lines left out ("// ... rest
// unchanged", "<!-- existing cards -->", "..."), if one does: it isn't one of the lines it
// finds, which would keep it. That the page has it somewhere else doesn't: a page with
// [...list] or "Loading…" in it would let any line of dots through.
//
// In an edit that drops or changes a line it finds, a line the guard's first version read as
// standing for lines left out (saidLeftOut) still does, whatever the rules in leftOut make of it.
// They let "// Everything below stays the same" and "// existing code for drawing the ship" through
// where new lines of the same kind stood in for the ones dropped (the ground's fillStyle and
// fillRect for the ship's), and the page lost the ship with nothing said. No test of the new lines
// tells a line changed in place from another of its kind put in its place: the 27B put a new card
// in place of the one it found. So a comment with those words beside a line it changes costs a
// whole page, as it did at first (Dec 4). Where a line of code it drops doesn't come back changed in
// place at all (changedInPlace), more words count.
func elidedIn(repl, find []string, after bool) string {
	var c cut
	more := false
	if !after && dropsLines(find, repl) {
		c = cutOf(find, repl)
		more = !changedInPlace(find, repl)
	}
	prev := ""
	for _, l := range repl {
		t := strings.TrimSpace(l)
		if t == "" {
			continue
		}
		if !slices.ContainsFunc(find, func(f string) bool { return strings.TrimSpace(f) == t }) && (leftOut(t, prev, c) || c.drops && saidLeftOut(t, prev, more)) {
			return t
		}
		prev = t
	}
	return ""
}

// saidLeftOut says whether a line reads as standing for lines left out by the words the guard's
// first version took for it (firstElidedRe), or with more, by more words (moreElidedRe, or a
// comment that is only "same", "as is"...: elidedWordRe). It counts in a comment, or in dotted text
// that isn't code nor script spreading a value ("...others" in a list).
func saidLeftOut(l, prev string, more bool) bool {
	s, commented := uncommented(l)
	if s == "" || len(s) >= 120 {
		return false
	}
	s = restNameRe.ReplaceAllString(s, "")
	said := firstElidedRe.MatchString(s) || more && (moreElidedRe.MatchString(s) || commented && elidedWordRe.MatchString(sayingWords(s)))
	if commented {
		return said
	}
	return said && dotsRe.MatchString(s) && !strings.ContainsAny(s, "<>;=(){}") && !spreadAt(s, prev)
}

// spreadAt says whether a line is script spreading a value ("...defaults,") where one can stand:
// after a line that opens a list, a call or an object, or goes on one.
func spreadAt(s, prev string) bool {
	return spreadRe.MatchString(s) && (inListRe.MatchString(prev) || prev == "" && strings.HasSuffix(s, ","))
}

// changedInPlace says whether every line of code an edit drops comes back as a new line that
// begins the same way up to its first sign (lineHead) and keeps half its words (alike):
// ctx.fillStyle = COLOURS.hazard as ctx.fillStyle = COLORS.hazard, not drawShip(ctx) as
// drawBorder(ctx). Another line of the same kind passes too (the ground's fillRect for the ship's),
// so it only says that no line dropped is plainly gone. An edit too big to compare line by line
// doesn't pass.
func changedInPlace(find, repl []string) bool {
	a, b := nonBlank(find), nonBlank(repl)
	dropped, added := linesNotIn(a, b), linesNotIn(b, a)
	if len(dropped)*len(added) > 1<<16 {
		return false
	}
	heads, words := make([]string, len(added)), make([][]string, len(added))
	for i, n := range added {
		heads[i], words[i] = lineHead(n), codeWords(n)
	}
	used := make([]bool, len(added))
next:
	for _, d := range dropped {
		h, w := lineHead(d), codeWords(d)
		for i := range added {
			if !used[i] && h != "" && h == heads[i] && alike(w, words[i]) > 0 {
				used[i] = true
				continue next
			}
		}
		return false
	}
	return true
}

// linesNotIn is the lines of code in a that b doesn't have as they are, each line of b standing
// for one of a.
func linesNotIn(a, b []string) []string {
	in := map[string]int{}
	for _, l := range b {
		in[l]++
	}
	var out []string
	for _, l := range a {
		if in[l] > 0 {
			in[l]--
		} else if codeLine(l) {
			out = append(out, l)
		}
	}
	return out
}

// lineHead is how a line begins, up to its first sign, spaces evened: "ctx.fillStyle", "let lives",
// "drawShip", "<h3", "} else".
func lineHead(l string) string {
	if i := strings.IndexAny(l, "=({>:;,"); i >= 0 {
		l = l[:i]
	}
	return strings.Join(strings.Fields(l), " ")
}

// namesGone says whether a line names a word of the lines of code an edit left out (cut.gone).
func namesGone(l string, c cut) bool {
	return slices.ContainsFunc(namedWords(l), func(n string) bool { return c.gone[n] })
}

// leftOut says whether a line of an edit's new lines stands for lines it doesn't give (prev is
// the new line before it; c, what the edit leaves out). A line of dots does, alone or before a
// comment, and so does text that begins with dots, or ends with them saying lines are still there
// ("... rest of the cards ..."): either would show on the page or break its script. A line of
// script that spreads a value ("...defaults,") doesn't, where one can stand. A comment does when
// the edit drops a line it finds, which the comment then stands for. If the edit leaves lines out
// with nothing in their place (lossy), any comment that speaks of lines still there or elsewhere
// does ("// Draw the ship here", "// other drawing calls", "// ship and stars kept"). If it gives
// a new line wherever it drops one, only one that can mean nothing else does: dots at its start,
// "// rest of the code", "<!-- existing cards -->", "// existing code for drawing the ship",
// "// code unchanged"; or one that says lines it left out stay, naming them ("<!-- engraving and
// warranty cards as before -->", "// existing ship and star drawing", where other lines took
// their place). Not "// Remaining lives" or "// Original code used COLOURS, which isn't defined",
// beside the line they change. Elsewhere a comment is only a comment, whatever it says: nothing is
// lost by it. elidedIn adds the first version's words to these (saidLeftOut).
func leftOut(l, prev string, c cut) bool {
	s, commented := uncommented(l)
	switch {
	case s == "":
		return false
	case dotsOnly(s):
		return !commented || c.drops
	case !commented:
		switch {
		case dotsFirstRe.MatchString(s):
			if spreadAt(s, prev) {
				return false // script spreading a value
			}
			w := sayingWords(s)
			return len(strings.Fields(w)) <= 3 || placeholderWordRe.MatchString(w)
		case dotsLastRe.MatchString(s) && !strings.ContainsAny(s, "<>{}=;"):
			return dotsLastWordRe.MatchString(sayingWords(s))
		}
		return false
	case !c.drops || len(s) >= 120:
		return false
	case codeLikeRe.MatchString(s):
		// Code commented out is a comment, but words in brackets aren't code ("<existing code>"), and
		// code with a comment after it can say it's still there ("drawShip(); drawStars(); // unchanged").
		in := bracketedRe.FindStringSubmatch(s)
		if in == nil {
			after, _ := uncommented(commentAfterRe.FindString(s))
			return after != "" && leftOutRe.MatchString(sayingWords(after))
		}
		s = in[1]
	}
	w := strings.Join(strings.Fields(restNameRe.ReplaceAllString(sayingWords(s), "")), " ")
	switch {
	case dotsFirstRe.MatchString(s), leftOutRe.MatchString(w):
		return true
	case dotsLastRe.MatchString(s) && (len(strings.Fields(w)) <= 2 || dotsLastWordRe.MatchString(w)):
		return true
	case (stillThereRe.MatchString(w) || stillNamedRe.MatchString(w)) && namesGone(s, c):
		return true
	}
	w = strings.Join(strings.Fields(restNameRe.ReplaceAllString(sayingWords(conditionRe.ReplaceAllString(s, " ")), "")), " ")
	return c.lossy && (dotsRe.MatchString(s) || placeholderWordRe.MatchString(w) && (c.names || placeholderWordRe.MatchString(withoutReasons(w))))
}

// withoutReasons is what a comment says without its words for why lines went (doneElsewhereRe). "helpers as defined
// above" gives no such reason: it stands for the helpers.
func withoutReasons(w string) string {
	return doneElsewhereRe.ReplaceAllStringFunc(w, func(s string) string {
		if strings.HasPrefix(s, "as ") {
			return s
		}
		return ""
	})
}

// uncommented is a line without the comment marks round it, and whether it had any.
func uncommented(l string) (string, bool) {
	s, commented := strings.TrimSpace(l), false
	for {
		t := strings.TrimSpace(commentEndsRe.ReplaceAllString(s, ""))
		if t == s {
			return s, commented
		}
		s, commented = t, true
	}
}

// dotsOnly says whether a line is only dots, in brackets or not, with a stop or a comment after
// them: "...", "…", ". . .", "[...]", "{...}", "...;", "... // rest of draw".
func dotsOnly(s string) bool {
	s = strings.Join(strings.Fields(strings.Trim(commentAfterRe.ReplaceAllString(s, ""), "[](){};, \t")), "")
	return s != "" && strings.Trim(s, ".…") == "" && (strings.Count(s, ".") >= 3 || strings.Contains(s, "…"))
}

// sayingWords is what a comment or a line of text says, word by word: lowercase, without its
// dots, brackets, stops or arrows ("existing code -> unchanged").
func sayingWords(s string) string {
	var out []string
	for _, w := range strings.FieldsFunc(strings.ToLower(s), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '-' && r != '\''
	}) {
		if strings.Trim(w, "-'") != "" {
			out = append(out, w)
		}
	}
	return strings.Join(out, " ")
}

// cut is what an edit that drops a line it finds leaves out.
type cut struct {
	drops bool            // a line it finds, changed or gone (dropsLines)
	lossy bool            // lines with nothing in their place, at some place in it
	names bool            // among those a line that gives a name to something, which the page may need
	gone  map[string]bool // the words of the lines of code it finds that none of its new lines keeps (namedWords)
}

// cutOf is what an edit that drops a line it finds leaves out. It's lossy when, at some place in
// it, more lines of code it finds are gone than new lines of code come, comments and dots aside.
// Its places are between the lines it keeps, as they were or changed (keptLines). Counted over the
// whole edit, new lines at one place hid lines left out at another: four lines of a gradient at the
// top of draw() let "// then draw the ship and stars as before" stand for the two calls at its end,
// and the page drew neither (Dec 4). Lines it had twice and has once now aren't left out
// (secondCopy).
func cutOf(find, repl []string) cut {
	a, b := nonBlank(find), nonBlank(repl)
	c := cut{drops: true, gone: map[string]bool{}}
	ka, kb := -1, -1
	for _, k := range append(keptLines(a, b), [2]int{len(a), len(b)}) {
		if out := a[ka+1 : k[0]]; !secondCopy(out, b) {
			if codeCount(out) > codeCount(b[kb+1:k[1]]) {
				c.lossy = true
				c.names = c.names || slices.ContainsFunc(out, func(l string) bool { return declaresRe.MatchString(strings.TrimSpace(l)) })
			}
			for _, l := range out {
				if codeLine(l) {
					for _, w := range namedWords(l) {
						c.gone[w] = true
					}
				}
			}
		}
		ka, kb = k[0], k[1]
	}
	return c
}

// secondCopy says whether lines an edit takes out are ones its new lines still have, every line of
// code of them as it was, among them one that gives a name to something: the page had them twice and
// broke by it ("Identifier 'headMat' has already been declared"). The edit that takes one copy out is
// the repair, whatever a comment beside it says ("created here once", Dec 25: a knight stayed black).
func secondCopy(out, repl []string) bool {
	names := false
	for _, l := range out {
		if !codeLine(l) {
			continue
		}
		if !slices.Contains(repl, l) {
			return false
		}
		names = names || declaresRe.MatchString(l)
	}
	return names
}

// nonBlank is lines trimmed, without the blank ones.
func nonBlank(lines []string) []string {
	var out []string
	for _, l := range lines {
		if t := strings.TrimSpace(l); t != "" {
			out = append(out, t)
		}
	}
	return out
}

// codeLine says whether a line is code: not a comment, nor dots.
func codeLine(l string) bool {
	s, commented := uncommented(l)
	return !commented && !dotsOnly(s)
}

// codeCount is how many of lines are code (codeLine).
func codeCount(lines []string) int {
	n := 0
	for _, l := range lines {
		if codeLine(l) {
			n++
		}
	}
	return n
}

// keptLines is the lines of find (a) that its new lines (b) keep, in order, each with the new line
// it stands as: the same line, or a line of code changed but keeping most of its words
// (ctx.fillStyle = "red" as ctx.fillStyle = g), the most alike first. None in an edit too big to
// compare line by line, which then counts as one place.
func keptLines(a, b []string) [][2]int {
	n, m := len(a), len(b)
	if n == 0 || m == 0 || n*m > 1<<20 {
		return nil
	}
	wa, wb := make([][]string, n), make([][]string, m)
	for i, l := range a {
		wa[i] = codeWords(l)
	}
	for j, l := range b {
		wb[j] = codeWords(l)
	}
	match := func(i, j int) float64 {
		if a[i] == b[j] {
			return 2
		}
		return alike(wa[i], wb[j])
	}
	w := make([]float64, (n+1)*(m+1)) // the most a[i:] and b[j:] keep, at w[i*(m+1)+j]
	at := func(i, j int) float64 { return w[i*(m+1)+j] }
	for i := n - 1; i >= 0; i-- {
		for j := m - 1; j >= 0; j-- {
			best := max(at(i+1, j), at(i, j+1))
			if s := match(i, j); s > 0 {
				best = max(best, s+at(i+1, j+1))
			}
			w[i*(m+1)+j] = best
		}
	}
	var kept [][2]int
	for i, j := 0, 0; i < n && j < m; {
		switch s := match(i, j); {
		case s > 0 && at(i, j) == s+at(i+1, j+1):
			kept = append(kept, [2]int{i, j})
			i, j = i+1, j+1
		case at(i+1, j) >= at(i, j+1):
			i++
		default:
			j++
		}
	}
	return kept
}

// codeWords is a line of code's names and words, lowercase, numbers aside; none for a comment.
func codeWords(l string) []string {
	if !codeLine(l) {
		return nil
	}
	var out []string
	for _, w := range strings.FieldsFunc(strings.ToLower(l), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '_' && r != '$'
	}) {
		if strings.IndexFunc(w, func(r rune) bool { return !unicode.IsDigit(r) }) >= 0 && !slices.Contains(out, w) {
			out = append(out, w)
		}
	}
	return out
}

// alike is how alike two lines of code are by their words (codeWords), from 0.5 for half of them
// shared to 1; 0 for less than half.
func alike(x, y []string) float64 {
	if len(x) == 0 || len(y) == 0 {
		return 0
	}
	both := 0
	for _, w := range x {
		if slices.Contains(y, w) {
			both++
		}
	}
	if s := 2 * float64(both) / float64(len(x)+len(y)); s >= 0.5 {
		return s
	}
	return 0
}

// namedWords is the words a line names, lowercase, four letters or more: its names split where their
// case changes (drawShip is draw and ship), and the words of its text; not the words that say lines
// stay ("same", "kept"), nor common ones.
func namedWords(l string) []string {
	var out []string
	for _, run := range strings.FieldsFunc(l, func(r rune) bool { return !unicode.IsLetter(r) }) {
		rs, from := []rune(run), 0
		for i := 1; i <= len(rs); i++ {
			if i < len(rs) && !(unicode.IsLower(rs[i-1]) && unicode.IsUpper(rs[i])) {
				continue
			}
			if w := strings.ToLower(string(rs[from:i])); utf8.RuneCountInString(w) >= 4 && !stillThereRe.MatchString(w) && !commonWords[w] && !slices.Contains(out, w) {
				out = append(out, w)
			}
			from = i
		}
	}
	return out
}

var (
	// a comment's words saying lines are still there: "as before", "unchanged", "stay here"
	stillThereRe = regexp.MustCompile(`\b(?:unchanged|untouched|unmodified|intact|identical|same|as before|as above|from before|as is|as-is|as they are|as they were|as it is|as it was|stays?|remains?|kept|keep|preserved|here|continues?|still)\b`)
	// words of four letters or more that name nothing on a page
	commonWords = map[string]bool{"this": true, "that": true, "these": true, "those": true, "with": true, "from": true, "your": true,
		"their": true, "have": true, "will": true, "they": true, "them": true, "then": true, "than": true, "when": true, "what": true,
		"there": true, "were": true, "been": true, "into": true, "only": true, "also": true, "each": true, "more": true, "most": true,
		"some": true, "other": true, "rest": true, "code": true, "line": true, "lines": true}
)

// dropsLines says whether an edit's new lines leave out a line it finds, changed or gone.
func dropsLines(find, repl []string) bool {
	left := map[string]int{}
	for _, l := range repl {
		left[strings.TrimSpace(l)]++
	}
	for _, f := range find {
		if t := strings.TrimSpace(f); t != "" {
			if left[t] == 0 {
				return true
			}
			left[t]--
		}
	}
	return false
}

var (
	pageHiddenRe = regexp.MustCompile(`(?is)<script\b.*?</script\s*>|<style\b.*?</style\s*>|<!--.*?-->`)
	// a tag, with any > in its quoted values (onclick="cards.forEach(c => c.flip())"); or, when a
	// stray quote leaves none that close before the next tag (target="_blank"", title='Don't'), to
	// its first >, as a tag
	pageTagRe = regexp.MustCompile(`<[a-zA-Z/!?](?:[^<>"']|"[^<"]*"|'[^<']*')*>|<[a-zA-Z/!?][^>]*>`)
)

// pageRuns is a page's visible text, as the runs of it between its tags: not its scripts,
// styles or comments.
func pageRuns(page string) []string {
	var out []string
	for _, part := range pageTagRe.Split(pageHiddenRe.ReplaceAllString(page, "<x>"), -1) {
		if t := strings.Join(strings.Fields(html.UnescapeString(part)), " "); t != "" {
			out = append(out, t)
		}
	}
	return out
}

// runWords is a run of text's words, lowercase: "Laser-cut." is laser and cut.
func runWords(run string) []string {
	return strings.FieldsFunc(strings.ToLower(run), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
}

// wordsGone is the visible text a change took off a page: asked to add a fifth card, the
// lab's 27B put it in place of the card it found, 4 times of 5, and the page still ran. It's
// the runs of text, in the page's order, that aren't on the page any more and whose words
// mostly aren't either; a word added to a run, part of one made bold or a link, or a typo
// fixed in one takes nothing off.
func wordsGone(was, now string) []string {
	runs, left := map[string]int{}, map[string]int{}
	for _, t := range pageRuns(now) {
		runs[t]++
		for _, w := range runWords(t) {
			left[w]++
		}
	}
	old := pageRuns(was)
	changed := make([]bool, len(old))
	for i, t := range old { // a run still there as it was keeps its words
		if runs[t] > 0 {
			runs[t]--
			for _, w := range runWords(t) {
				left[w]--
			}
		} else {
			changed[i] = true
		}
	}
	var gone []string
	for i, t := range old {
		if !changed[i] || strings.IndexFunc(t, unicode.IsLetter) < 0 {
			continue
		}
		ws, lost := runWords(t), 0
		for _, w := range ws {
			if left[w] > 0 {
				left[w]--
			} else {
				lost++
			}
		}
		if 2*lost > len(ws) && !slices.Contains(gone, t) {
			gone = append(gone, t)
		}
	}
	return gone
}

// editedReply is a reply whose edits went into the page, as the chat keeps and shows it:
// its words, with the whole page where its edits were, in a fence the page can't close
// (and under the label its page had, for Save files). Its edits go, and with them each code
// block they're in, whole, whatever its fence (```` or ~~~, "``` html", "```html:index.html")
// or what else it holds (a line before the first FIND), and what stands between them. Its other
// code blocks stay, a block never closed closed. One that a reader of the chat could take for a
// page, or close elsewhere, goes too: pageInReply, newestPage and app.js's showsPage and
// holdsPage find the page Chimera put in, and only that one. Left open, the block of edits
// swallowed the page, and the next change went into the page from before it (the review, Dec 3).
// A carriage return of its own ends a line here, as it does to md(): before a snippet's fence, Go
// read the fence as words and md() as a fence, whose block swallowed the page (Dec 4).
func editedReply(reply, page, label string) string {
	reply = strings.ReplaceAll(strings.ReplaceAll(reply, "\r\n", "\n"), "\r", "\n")
	locs := pageEditRe.FindAllStringIndex(reply, -1)
	if len(locs) == 0 {
		return reply
	}
	parts := replyParts(reply, locs)
	first, last := -1, -1 // the parts the page goes in place of
	for i, p := range parts {
		if p.edits {
			if first < 0 {
				first = i
			}
			last = i
		}
	}
	var head, between, tail []string
	for i, p := range parts {
		other := p.page && p.plain && otherPage(parts, i, page, label)
		switch {
		case i >= first && i <= last:
			switch {
			case other: // with its label, after the page
				between = append(between, parts[i-1].label+"\n\n"+p.text)
			case p.plain && p.shut && askBlockRe.MatchString(p.text): // a request for things to be made
				between = append(between, p.text)
			}
			continue
		case p.fence != "" && (!p.plain || p.page && !other):
			continue
		}
		if p.fence != "" && !p.shut {
			p.text += "\n" + p.fence
		}
		if i < first {
			head = append(head, p.text)
		} else {
			tail = append(tail, p.text)
		}
	}
	fence := tickFence(page)
	block := fence + "html\n" + strings.TrimRight(page, "\n") + "\n" + fence
	if label != "" {
		block = label + "\n\n" + block
	}
	var out []string
	for _, p := range slices.Concat([]string{strings.TrimRight(strings.Join(head, "\n"), " \t\n"), block}, between, []string{strings.TrimLeft(strings.Join(tail, "\n"), " \t\n")}) {
		if p != "" {
			out = append(out, p)
		}
	}
	return strings.Join(out, "\n\n")
}

// askBlockRe is the fence of a block asking for things to be made (assets.go), which stays in an
// edited reply also when it stood between edits.
var askBlockRe = regexp.MustCompile("^[ \t]*`{3,}[ \t]*chimera-(?:assets|characters)[ \t]*\n")

// replyPart is a stretch of a reply: its words, an edit, or a code block (from its opening
// fence to the end of its closing one, or of the reply when it's never closed).
type replyPart struct {
	text  string
	fence string // a code block's opening backticks or tildes
	edits bool   // an edit, or a code block with edits in it
	shut  bool   // a code block's closing fence is in it
	plain bool   // a code block every reader of the chat reads as this one
	page  bool   // a code block holding a whole page
	body  string // a code block's lines between its fences
	label string // words' last line, when it names an HTML file (pageLabelRe)
}

// otherPage says whether code block i of a reply is a whole page for another file than the page
// its edits went into (under label), and smaller: a new about.html beside an edit linking to it.
// It stays, and readers that take a reply's biggest page (pageBlock, holdsPage in app.js) still
// find the edited one. A block of the edits isn't one, whatever its label: an edit to <body> under
// "**game.html**" stayed as raw edits, and Save files saved them as game.html (Dec 4).
func otherPage(parts []replyPart, i int, page, label string) bool {
	if i == 0 || parts[i].edits || len(parts[i].body) >= len(strings.TrimRight(page, "\n")) {
		return false
	}
	return otherFile(parts[i-1].label, label)
}

// otherFile says whether a page's label names another file than label, the label of the page edits
// go into. A page with no label is the page index.html would be.
func otherFile(l, label string) bool {
	name, edited := labelFile(l), labelFile(label)
	return name != "" && name != edited && (edited != "" || name != "index.html" && name != "index.htm")
}

// labelFile is the file a page's label names: lowercase, with its folder.
func labelFile(label string) string {
	name := strings.ToLower(strings.TrimPrefix(pageFileRe.FindString(label), "/"))
	for strings.HasPrefix(name, "./") {
		name = name[2:]
	}
	return name
}

// replyParts is a reply's words, edits (at locs, whole lines) and code blocks, as the chat's
// readers find the blocks: pageBlock (and holdsPage in app.js, which reads as it does), and md
// and showsPage in app.js. A line beginning with three or more backticks or tildes opens one,
// whatever follows them on the line, and only a line of as many or more of them closes it. The
// readers part where a fence is indented as code, for ``` in a ~~~ block (pageBlock knows only
// backticks), or where a fence comes after a space only one of them takes for one (U+0085 is a
// space to Go, U+FEFF to JavaScript): such a block isn't plain. A snippet's fence after U+FEFF
// opened a block to md() alone, which swallowed the page Chimera put in.
func replyParts(reply string, locs [][]int) []replyPart {
	type line struct {
		text string
		edit bool
	}
	var lines []line
	for at, e := 0, 0; at <= len(reply); {
		for e < len(locs) && locs[e][0] < at {
			e++
		}
		if e < len(locs) && locs[e][0] == at {
			lines = append(lines, line{reply[at:locs[e][1]], true})
			at, e = locs[e][1]+1, e+1
			continue
		}
		end := strings.IndexByte(reply[at:], '\n')
		if end < 0 {
			end = len(reply) - at
		}
		lines = append(lines, line{text: reply[at : at+end]})
		at += end + 1
	}
	var parts []replyPart
	var words []string
	flush := func() {
		if len(words) > 0 {
			w := replyPart{text: strings.Join(words, "\n")}
			if t := strings.TrimRight(w.text, " \t\n"); t != "" {
				if l := strings.TrimSpace(t[strings.LastIndexByte(t, '\n')+1:]); len(l) < 120 && pageLabelRe.MatchString(l) {
					w.label = l
				}
			}
			parts, words = append(parts, w), nil
		}
	}
	for i := 0; i < len(lines); i++ {
		l := lines[i]
		fence, indent, odd := fenceOf(l.text)
		if fence == "" && !l.edit {
			words = append(words, l.text)
			continue
		}
		flush()
		if l.edit {
			parts = append(parts, replyPart{text: l.text, edits: true})
			continue
		}
		b := replyPart{fence: fence, plain: indent <= 3 && !odd}
		block := []string{l.text}
		for i++; i < len(lines); i++ {
			l := lines[i]
			block = append(block, l.text)
			if l.edit {
				b.edits = true
				continue
			}
			if f, in, _ := fenceOf(l.text); f != "" && f[0] == fence[0] && len(f) >= len(fence) && strings.TrimFunc(l.text, fenceSpace) == f {
				b.shut, b.plain = true, b.plain && in <= 3 && !strings.ContainsAny(l.text, "\u0085\ufeff") // before the fence or after it
				break
			}
			if fence[0] == '~' && strings.HasPrefix(strings.TrimSpace(l.text), "```") {
				b.plain = false
			}
		}
		body := block[1:]
		if b.shut {
			body = body[:len(body)-1]
		}
		b.text, b.body = strings.Join(block, "\n"), strings.Join(body, "\n")
		b.page = wholePage(b.body)
		parts = append(parts, b)
	}
	flush()
	return parts
}

// fenceOf is the backticks or tildes a line of a reply opens or closes a code block with, three
// or more, after spaces that one of the chat's readers takes for spaces; how many spaces; and
// whether one of them is a space to only one of the readers (odd).
func fenceOf(l string) (string, int, bool) {
	t := strings.TrimLeftFunc(l, fenceSpace)
	for _, c := range "`~" {
		if n := len(t) - len(strings.TrimLeft(t, string(c))); n >= 3 {
			lead := l[:len(l)-len(t)]
			return t[:n], utf8.RuneCountInString(lead), strings.ContainsAny(lead, "\u0085\ufeff")
		}
	}
	return "", 0, false
}

// fenceSpace is a space to Go's readers (unicode.IsSpace) or to JavaScript's (\s, with U+FEFF).
func fenceSpace(r rune) bool { return unicode.IsSpace(r) || r == '\ufeff' }

// mdSpace is a space to md() in app.js (JavaScript's \s): one to Go too (unicode.IsSpace), but
// U+0085, and U+FEFF.
func mdSpace(r rune) bool { return r == '\ufeff' || r != '\u0085' && unicode.IsSpace(r) }

// leadSpace is how many spaces a line begins with, as md() counts them (a tab is one).
func leadSpace(l string) int {
	return utf8.RuneCountInString(l[:len(l)-len(strings.TrimLeftFunc(l, mdSpace))])
}

// pageLabelRe is a line naming an HTML file, which a code block under it is saved as.
var pageLabelRe = regexp.MustCompile("(?i)^(?:#{1,6}\\s+)?(?:[-*+]\\s+)?(?:(?:file ?name|file|path)\\s*:\\s*)?(?:\\*\\*|__|`)?[\\w./-]+\\.html?(?:\\*\\*|__|`)?:?$")

// pageBlock is the biggest whole page in a reply, as pageInReply finds it, and where it
// stands: from its opening fence to the end of its closing one, or the page itself when it
// was written bare. The reply's line ends are \n here. A code block of edits isn't a page,
// even with <body> in what it finds, in any form (pageApart). A fence indented four spaces or
// more is text, as it is to md() in app.js: a code sample's fence in a page's <pre> ended the
// page there, so Change it edited a page cut short that the chat showed whole, and the reply
// lost the page's end. A fence after a space md() doesn't take for one (U+0085) is text too, and
// one after U+FEFF, which it does take, is a fence (mdSpace): the server ended a page at the
// first, and the chat at the second (Dec 4).
func pageBlock(content string) (page string, from, to int, ok bool) {
	content = strings.ReplaceAll(content, "\r\n", "\n")
	if !pageFenceRe.MatchString(content) {
		if loc := barePageRe.FindStringIndex(content); loc != nil && !editMarksRe.MatchString(content) {
			return content[loc[0]:loc[1]], loc[0], loc[1], true
		}
		return "", 0, 0, false
	}
	lines := strings.Split(content, "\n")
	starts := make([]int, len(lines))
	for i, n := 1, 0; i < len(lines); i++ {
		n += len(lines[i-1]) + 1
		starts[i] = n
	}
	for i := 0; i < len(lines); i++ {
		l := strings.TrimFunc(lines[i], mdSpace)
		if !strings.HasPrefix(l, "```") || leadSpace(lines[i]) > 3 {
			continue
		}
		fence := l[:len(l)-len(strings.TrimLeft(l, "`"))]
		lang := strings.ToLower(strings.TrimFunc(strings.TrimLeft(l, "`"), mdSpace))
		j := i + 1
		for ; j < len(lines); j++ {
			if t := strings.TrimFunc(lines[j], mdSpace); strings.HasPrefix(t, fence) && strings.Trim(t, "`") == "" && leadSpace(lines[j]) <= 3 {
				break
			}
		}
		if j >= len(lines) {
			break // never closed: the reply was cut off in it
		}
		body := strings.Join(lines[i+1:j], "\n")
		if (lang == "html" || lang == "htm" || strings.HasPrefix(lang, "html ")) && wholePage(body) && len(body) > len(page) && !editMarksRe.MatchString(body) && pageApart(body) {
			page, from, to, ok = body, starts[i], starts[j]+len(lines[j]), true
		}
		i = j
	}
	return page, from, to, ok
}

// pageApart says whether a code block holds a whole page apart from edits in another form: what
// the lines of an edit's markers enclose, from its opener to its end ("<<<<<<< SEARCH" to ">>>>>>>
// REPLACE", "<<<<<<< HEAD" to ">>>>>>> updated"), aside. A ```html block of such an edit to <body>
// was a page, and its markers what a page holds, so it went missing while the edits beside it went
// in (Dec 4). A page with a conflict shown in its <pre> is still a page.
func pageApart(body string) bool {
	var kept []string
	in := false
	for _, l := range strings.Split(body, "\n") {
		switch {
		case !in && editOpenRe.MatchString(l):
			in = true
		case in:
			in = !editCloseRe.MatchString(l)
		default:
			kept = append(kept, l)
		}
	}
	return wholePage(strings.Join(kept, "\n"))
}

// pageLabel is the line naming the file over a reply's page, if it has one.
func pageLabel(content string) string {
	_, from, _, ok := pageBlock(content)
	if !ok {
		return ""
	}
	before := strings.TrimRight(strings.ReplaceAll(content, "\r\n", "\n")[:from], " \t\n")
	l := strings.TrimSpace(before[strings.LastIndexByte(before, '\n')+1:])
	if len(l) < 120 && pageLabelRe.MatchString(l) {
		return l
	}
	return ""
}

// pageNow is the page as it stands now in what a chat sends its model: the newest a reply
// holds, as the chat keeps it (your own changes to its code in, a compacted part's pages
// out), and where.
type pageNow struct {
	Page    string
	At      int  // its reply's index in the messages sent, -1 for none
	Attach  bool // no reply sent holds it as it is (its own is sent as the edits it wrote): it goes after the newest message
	OnePage bool // the chat sends one copy of it: its model is shown edits, or its next message asks for them (chatHistoryPage)
	Others  bool // with OnePage, the chat also sends another page whole, which edits sent all the same may be for
}

// A reply that wrote a page into the chat's folder with an engine's tools stops the search: the
// chat shows that page under it, from the folder, and no reply holds it. A change went into the
// older reply's page, dropping the engine's (Dec 4).
func newestPage(msgs []SessionMessage) pageNow {
	for i := len(msgs) - 1; i >= 0; i-- {
		m := msgs[i]
		if m.Role != "assistant" || m.Status == "pending" {
			continue
		}
		if wrotePage(m) {
			break
		}
		if m.Status == "error" || m.Content == "" {
			continue
		}
		if p, ok := pageInReply(m.Content); ok {
			return pageNow{Page: p, At: i, Attach: sentAsEdits(msgs, i)}
		}
	}
	return pageNow{At: -1}
}

// wrotePage says whether a reply wrote a page into the chat's folder with its tools (an engine's
// write_file or edit_file of an HTML file), as app.js's pagesWritten finds them.
func wrotePage(m SessionMessage) bool {
	if len(m.Pages) > 0 { // what a run made (long_run_made.go)
		return true
	}
	for _, r := range m.Rounds {
		for _, c := range r.Calls {
			if c.Error || c.Name != "write_file" && c.Name != "edit_file" {
				continue
			}
			path := c.File
			if path == "" {
				var args struct {
					Path string `json:"path"`
				}
				raw := []byte(c.Args)
				var s string
				if json.Unmarshal(raw, &s) == nil { // arguments sent as a string of JSON
					raw = []byte(s)
				}
				if json.Unmarshal(raw, &args) == nil {
					path = args.Path
				}
			}
			if p := strings.ToLower(strings.TrimSpace(path)); strings.HasSuffix(p, ".html") || strings.HasSuffix(p, ".htm") {
				return true
			}
		}
	}
	return false
}

// sentAsEdits says whether reply i goes to its model as the edits it wrote: they went into the
// page, and its message asked for edits. One that sent edits all the same, to a message that
// asked for the whole page (typed as usual, or Chimera's own), goes as the chat shows it, with the
// whole page, so the model isn't shown answering a request for the whole page with edits.
func sentAsEdits(msgs []SessionMessage, i int) bool {
	return msgs[i].Edits != "" && i > 0 && msgs[i-1].Role == "user" && msgs[i-1].EditLine == pageEditAsk
}

// line is what goes after the newest message for it.
func (p pageNow) line() string {
	if !p.Attach || p.Page == "" {
		return ""
	}
	fence := tickFence(p.Page)
	return pageNowHead + "\n\n" + fence + "html\n" + strings.TrimRight(p.Page, "\n") + "\n" + fence
}

// chatHistoryPage is chatHistory, and the page as it stands now. In a chat with edits in it
// (or whose next message asks for them: editing), a reply whose edits went into the page
// goes as the model wrote it (sentAsEdits), one copy of the page goes (pageNow.line goes after
// the newest message when no reply holds it as it is), and each older copy goes as a line
// saying so (olderCopies). Other pages in the chat, and other chats, go as they always have.
// A chat with edits is one whose model is shown edits: a reply's went in, or a reply to a request
// for edits goes as it was written, its edits not put in (they didn't fit, nor those sent for the
// whole page; or things were made beside them). Shown them, a model answers in their form too.
func chatHistoryPage(msgs []SessionMessage, st *ChatStart, editing bool) ([]ChatMessage, pageNow) {
	now := newestPage(msgs)
	onePage := editing
	for i, m := range msgs {
		onePage = onePage || m.Edits != "" || m.Role == "assistant" && m.Status != "pending" && m.Status != "error" && m.Content != "" &&
			i > 0 && msgs[i-1].Role == "user" && msgs[i-1].EditLine == pageEditAsk
	}
	now.OnePage = onePage
	var older map[int]bool
	if onePage {
		older = olderCopies(msgs, now.At)
		now.Others = otherPages(msgs, now.At, older)
	}
	var out []ChatMessage
	var from []int // the message each of out's came from
	for i, m := range msgs {
		m.Content = runSaid(m)
		if m.Role == "assistant" && (m.Status == "pending" || m.Status == "error" || m.Content == "") {
			continue
		}
		// In a chat with a start, a Head's reply isn't a turn of the model's own but Chimera's line
		// after the message it answered (headReplyLine, chat_notes.go).
		if st != nil && m.Role == "assistant" && m.Plugin != "" {
			if n := len(out); n > 0 && out[n-1].Role == "user" {
				out[n-1].Content = withNotesLine(out[n-1].Content, headReplyLine(m))
			} else {
				out = append(out, ChatMessage{Role: "user", Content: headReplyLine(m)})
				from = append(from, i)
			}
			continue
		}
		content := m.Content
		switch {
		case m.Role == "user":
			if strings.HasPrefix(m.NetLine, whomToAsk) { // from when the chat had its tools: this one has none
				m.NetLine = ""
			}
			content = withNotesLine(withNotesLine(withNotesLine(withNotesLine(withFilesNote(content, m.FilesNote), sentNotes(m)), m.SkillLine), m.DocsLine), m.EditLine)
		case sentAsEdits(msgs, i):
			content = m.Edits
		case older[i]:
			if _, a, b, ok := pageBlock(content); ok {
				gone := pageGoneLater
				if now.Attach {
					gone = pageGone
				}
				content = strings.ReplaceAll(content, "\r\n", "\n")
				content = content[:a] + gone + content[b:]
			}
		}
		c := ChatMessage{Role: m.Role, Content: content}
		if pics := sentPictures(m); m.Role == "user" && len(pics) > 0 { // its own, then its visual memory's brief's
			c.extra = &engineExtra{pictures: pics} // run sends them, or a line in their place (ollamaPictures)
		}
		out = append(out, c)
		from = append(from, i)
	}
	kept := lastForty(out)
	if now.At >= 0 && onePage && !slices.Contains(from[len(out)-len(kept):], now.At) {
		now.Attach = true // its reply is past the last forty: the page goes after the newest message
	}
	return kept, now
}

// otherPages says whether a chat's replies hold a page besides reply at's and its older copies.
func otherPages(msgs []SessionMessage, at int, older map[int]bool) bool {
	for i, m := range msgs {
		if m.Role != "assistant" || m.Status == "pending" || m.Status == "error" || i == at || older[i] {
			continue
		}
		if _, ok := pageInReply(m.Content); ok {
			return true
		}
	}
	return false
}

// fixesNewest says whether Ask it to fix that's message is about the page a change goes into (the
// newest page of msgs): the play that found the problems it lists was that page's, or, when no kept
// play found them (they were written over, or the play wasn't kept), the chat has no other page. The
// fix button shows under every page whose play failed, and a fix under snake.html, before
// tetris.html, had its edits put into tetris (Dec 4).
func fixesNewest(msgs []SessionMessage, text string) bool {
	at := newestPage(msgs).At
	if at < 0 {
		return true // no page to put edits in: the whole page is asked for anyway
	}
	if i := fixFor(msgs, text); i >= 0 {
		return i == at
	}
	return !otherPages(msgs, at, olderCopies(msgs, at))
}

// fixFor is the reply whose play found every problem Ask it to fix that's message lists, one per "- "
// line, the newest first; -1 when none did.
func fixFor(msgs []SessionMessage, text string) int {
	listed := map[string]bool{}
	for _, l := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		if p, ok := strings.CutPrefix(strings.TrimSpace(l), "- "); ok {
			listed[strings.TrimSpace(p)] = true
		}
	}
	for i := len(msgs) - 1; i >= 0; i-- {
		pc := msgs[i].PageCheck
		if msgs[i].Role != "assistant" || pc == nil || len(pc.Problems) == 0 {
			continue
		}
		all := true
		for _, p := range pc.Problems {
			all = all && listed[strings.TrimSpace(strings.SplitN(p, "\n", 2)[0])]
		}
		if all {
			return i
		}
	}
	return -1
}

// olderCopies is the replies before reply at that hold an older copy of its page. Going back from
// it: the page each copy was made from (madeFrom), and any page with the same key as a copy. A
// page with another file's name, or another <title>, is another page and goes whole: a chat with
// snake.html and tetris.html, after one edit to tetris, sent no snake page, and told the model it
// was an older tetris (the review, Dec 3). A page renamed in a message typed as usual can't be
// told from a new one, so it goes whole too, as every page went before edits.
func olderCopies(msgs []SessionMessage, at int) map[int]bool {
	older := map[int]bool{}
	if at < 0 {
		return older
	}
	k, _ := keyOf(msgs[at].Content)
	keys, from := []pageKey{k}, madeFrom(msgs, at)
	for i := at - 1; i >= 0; i-- {
		m := msgs[i]
		if m.Role != "assistant" || m.Status == "pending" || m.Status == "error" || m.Content == "" {
			continue
		}
		k, ok := keyOf(m.Content)
		if !ok {
			continue
		}
		if from || slices.ContainsFunc(keys, k.same) {
			older[i] = true
			keys, from = append(keys, k), madeFrom(msgs, i)
		} else {
			from = false // the page before a copy was made from it, not one further back
		}
	}
	return older
}

// madeFrom says whether reply i's page was made from the page before it in the chat: its edits
// went into it, or its message asked for a change to it (Ask it to fix that, in its words of any
// version, Change it, or Chimera's own message asking for the whole game with what was made).
func madeFrom(msgs []SessionMessage, i int) bool {
	if msgs[i].Edits != "" {
		return true
	}
	if i == 0 || msgs[i-1].Role != "user" {
		return false
	}
	u := msgs[i-1]
	return u.EditLine == pageEditAsk || u.EditLine == pageWholeAsk || asksForFix(u.Content) || u.By == byChimera
}

// pageKey is what tells one page in a chat from another: the file its label names (lowercase,
// with its folder: snake/index.html isn't tetris/index.html), and its <title> (its words, lowercase).
type pageKey struct{ name, title string }

var (
	pageFileRe  = regexp.MustCompile(`(?i)[\w./-]+\.html?\b`)
	pageTitleRe = regexp.MustCompile(`(?is)<title\b[^>]*>(.*?)</title\s*>`)
	pageBodyRe  = regexp.MustCompile(`(?i)<body\b`)
)

// keyOf is the key of a reply's page, if it holds one. Its <title> is the one before its <body>,
// not an SVG's further on.
func keyOf(content string) (pageKey, bool) {
	page, ok := pageInReply(content)
	if !ok {
		return pageKey{}, false
	}
	k := pageKey{name: labelFile(pageLabel(content))}
	head := page
	if at := pageBodyRe.FindStringIndex(page); at != nil {
		head = page[:at[0]]
	}
	if m := pageTitleRe.FindStringSubmatch(head); m != nil {
		k.title = strings.ToLower(strings.Join(strings.Fields(html.UnescapeString(m[1])), " "))
	}
	return k, true
}

// same says whether two pages are one, as far as their keys tell: the same file when both name
// one, else the same <title> when both have one. Two pages with neither count as one, as all of a
// chat's pages did; a page told by its file from one told by its title, or from one with neither,
// is another page.
func (k pageKey) same(o pageKey) bool {
	switch {
	case k.name != "" && o.name != "":
		return k.name == o.name
	case k.title != "" && o.title != "":
		return k.title == o.title
	}
	return k == pageKey{} && o == pageKey{}
}

// pageEditJob is a reply that's to be edits to the page: what they go into, and how it went.
type pageEditJob struct {
	base   string // the page as the model was sent it
	label  string // the line naming its file over it, if any
	line   string // the EditLine its message went with, which the whole page asked for replaces
	think  string // the thinking its request went with
	whole  bool   // it answers a request for the whole page: its edits didn't fit, or it wrote one instead
	edits  string // the reply as the model wrote it, when its edits went in
	failed string // the edits that didn't fit, when the whole page was asked for
	has    bool   // all that they ask for is on the page already
	need   int    // the window a whole page would need, thinking aside
	alone  int    // the same, asked for with only the page and the message (pageAlone)
	kept   bool   // its edits didn't fit, and it stays as written: the window can't hold a whole page, edits sent for one didn't fit either, or the next reply writes it
	others bool   // its message didn't ask for edits, and the chat sends another page whole: edits sent all the same don't say which they're for
}

// bigEnoughForEdits says whether a chat's model is a 12B or bigger: those are asked for
// edits with thinking off. In the lab thinking didn't shorten for edits, and with it off the
// 27B passed all five thinking tasks, the hard fix too, at a third of the tokens; the real
// fix this began from thought for about 22K tokens. Of smaller models the lab can't say.
func (a *App) bigEnoughForEdits(req chatReq) bool {
	if req.Model == "" {
		return false
	}
	b := 0.0
	if m, _, ok := a.chatModel(req); ok {
		b = m.ParamsB
	}
	if b == 0 && a.ollama != nil {
		for _, m := range a.ollama.State().Models {
			if normModel(m.Name) == normModel(req.Model) {
				b = max(b, m.ParamsB, parseParamsB(m.ParamSize))
			}
		}
	}
	if b == 0 && a.node != nil {
		for _, d := range a.node.devices() {
			for _, m := range d.Models {
				if normModel(m.Name) == normModel(req.Model) {
					b = max(b, m.ParamsB, parseParamsB(m.ParamSize))
				}
			}
		}
	}
	if b == 0 { // by its name: qwen3.8:27b, mistral-small-24b
		if m := modelSizeRe.FindStringSubmatch(strings.ToLower(req.Model)); m != nil {
			b = parseParamsB(m[1] + "b")
		}
	}
	return b >= 11.5
}

var modelSizeRe = regexp.MustCompile(`[:\-_](\d+(?:\.\d+)?)b\b`)

// applyPageEdits puts a finished reply's edits into the page it was sent, and shows the
// reply as its words with the whole page. When they don't all fit (or there are none, or the
// reply was cut off), the page stays as it was and the same message is asked again for the
// whole page, into this reply; final is then that one's end. A whole page written instead
// of edits is taken as it is, and so are edits sent again for the whole page, when they fit.
// later says the next reply writes the whole page anyway (Chimera's message on things this one
// asked for, which were made): then it isn't asked for here.
func (g *GenManager) applyPageEdits(ctx context.Context, gen *generation, req chatReq, sreq submitReq, final genEvent, later bool) genEvent {
	job := gen.edit
	content, thinking, _ := gen.Snapshot()
	w, who := g.app.chatWindow(req)
	asks := !later && (w == 0 || job.need <= w)                  // a whole page can be asked for here (below),
	alone := !later && !job.others && (w == 0 || job.alone <= w) // or with only the page and the message
	// A whole page written instead of edits is taken as it is when no edit was read. Beside markers
	// it can't read, it's taken too, unless it's a page for another file, or an edit in another form
	// stands beside it (editBesidePage) and the whole page can be asked for. Words naming the form
	// ("I didn't use `<<<<<<< FIND`.") asked for the whole page a second time, and kept the first as
	// edits that didn't fit (Dec 4). Where it can't be asked for, the reply's page became the page
	// all the same, under a note saying the page stayed as it was.
	if edits, bad := parsePageEdits(content); final.DoneReason != "length" && len(edits) == 0 &&
		(bad == "" || !pageEditRe.MatchString(content) && !otherFile(pageLabel(content), job.label) && !((asks || alone) && editBesidePage(content, job.base))) {
		if page, ok := pageInReply(content); ok && len(page) >= len(job.base)/2 {
			job.whole = true // a whole page, as asked for next time (or it would answer edits with pages)
			gen.addNote("It wrote the whole page out instead of edits.")
			return final
		}
	}
	why := g.putEdits(gen, content, thinking, final, "")
	if why == "" {
		return final
	}
	if later {
		log.Printf("chat %s: the edits didn't fit the page (%s); the next reply writes it whole", gen.sessionID, why)
		job.kept = true
		g.notThatLine(gen)
		gen.addNote("Its edits didn't fit the page (" + strings.TrimSuffix(why, ".") + "), so the page stays as it was, and the next reply writes the whole game with what was made.")
		return final
	}
	// They don't fit: the page stays as it was, and the whole page is asked for, if the model's
	// window can hold one. Otherwise that would only be cut off too: with a skill line and the page,
	// the 12B here (16K) ran out of room for a rename's edits, and then for the page (Dec 3).
	if !asks && !alone {
		log.Printf("chat %s: the edits didn't fit the page (%s), and a whole page wouldn't fit %s", gen.sessionID, why, who)
		job.kept = true
		g.notThatLine(gen)
		gen.addNote(fmt.Sprintf("Its edits didn't fit the page (%s), so the page stays as it was. A whole page wouldn't fit either: it would need about %s tokens, and %s holds %s. Ask again, or pick a model with a bigger window.",
			strings.TrimSuffix(why, "."), fmtK(job.need), who, fmtK(w)))
		return final
	}
	log.Printf("chat %s: the edits didn't fit the page (%s); asking for the whole page", gen.sessionID, why)
	if ctx.Err() != nil {
		return final
	}
	msgs := slices.Clone(sreq.Messages)
	last := &msgs[len(msgs)-1]
	last.Content = strings.TrimRight(strings.TrimSuffix(last.Content, job.line), "\n")
	if job.has && asksForFix(last.Content) {
		last.Content = withNotesLine(last.Content, pageHasIt)
	}
	last.Content = withNotesLine(last.Content, pageWholeAsk)
	ask := func(ms []ChatMessage, status string) genEvent {
		gen.emit(genEvent{Type: "replay", EditsFailed: job.failed})
		gen.emit(genEvent{Type: "status", Reason: status})
		job.whole, sreq.Messages = true, ms
		next := g.prompt(ctx, gen, req, sreq)
		next.Tokens += final.Tokens
		next.PromptTokens += final.PromptTokens
		next.Credits += final.Credits
		final = next
		return next
	}
	next, done, gone, fix := final, false, onlyPageGone(content), asksForFix(last.Content)
	if gone {
		gen.addNote("Its reply was only a line of Chimera's that stands for an earlier page, so Chimera asked for the whole page.")
	} else {
		job.failed = content
		gen.addNote("Its edits didn't fit the page (" + strings.TrimSuffix(why, ".") + "), so Chimera kept the page as it was and asked for the whole page.")
	}
	if asks && (!gone || job.others) {
		next = ask(msgs, "Its edits didn't fit the page: asking for the whole page…")
		if done, why = g.wholePageCame(ctx, gen, next, fix, "It sent edits again, and these fit: "); done {
			return next
		}
	}
	// Neither a page nor edits that fit: asked once more, with nothing around it but the page and the
	// message (pageAlone), unless the message may mean another page of the chat. On Dec 25 small models
	// got this far four times in eleven repairs. Two gave back Chimera's line for an earlier page, all
	// that their own replies said in what they were sent; one said that the page was fine, and one sent
	// edits that didn't fit either.
	if alone {
		log.Printf("chat %s: asking for the whole page with only the page (%s)", gen.sessionID, why)
		next = ask(pageAlone(msgs, job.base), "Asking once more for the whole page…")
		if done, why = g.wholePageCame(ctx, gen, next, fix, "Asked once more, it sent edits, and these fit: "); done {
			return next
		}
	}
	log.Printf("chat %s: the whole page never came (%s)", gen.sessionID, why)
	job.kept = true
	g.notThatLine(gen)
	gen.addNote("The whole page didn't come (" + strings.TrimSuffix(why, ".") + "), so the page stays as it was. Ask again, or pick another model.")
	return next
}

// editRoom is the room a reply of edits gets when there's none for a whole page. Of the night's eleven
// repairs on Dec 25, the longest reply of edits that went in took 1,600 tokens.
const editRoom = 4096

// fitEdits fits a request for edits into the window of the model it goes to. need is what it takes
// with room to write the whole page again, since edits that don't fit end in that. A computer of the
// network turned such a request down when its model held less ("doesn't lend … with enough room for
// this much text"), so in a 32K window no page over about 45 KB could be changed, nor one whose first
// reply had run long (Dec 25). Now the chat goes with room for edits alone, or, when that's too much
// as well, only the page and the message do.
func (g *GenManager) fitEdits(gen *generation, req chatReq, history []ChatMessage, need, pics int) ([]ChatMessage, int) {
	w, who := g.app.chatWindow(req)
	if w == 0 || need <= w {
		return history, need
	}
	if historyTokens(history)+pics+editRoom <= w {
		return history, w
	}
	alone := pageAlone(history, gen.edit.base)
	if historyTokens(alone)+pics+editRoom > w {
		return history, need
	}
	gen.addNote(fmt.Sprintf("%s holds %s tokens, too few for this whole chat, so only the page and this message went to it.", who, fmtK(w)))
	return alone, min(gen.edit.alone, w)
}

// notThatLine puts words of its own in the place of a reply that's only Chimera's line for an older
// copy of the page (onlyPageGone), which would stand in the chat as if Chimera had said it.
func (g *GenManager) notThatLine(gen *generation) {
	if reply, thinking, _ := gen.Snapshot(); onlyPageGone(reply) {
		gen.emit(genEvent{Type: "replay", Content: "I didn't change the page.", Thinking: thinking, EditsFailed: gen.edit.failed})
	}
}

// wholePageCame says whether a reply asked for the whole page can stay as it is: it holds a page, or
// it ended some other way (stopped, failed). One that sent edits again has them put into the same
// page, all or none, and its message is kept asking for edits, so later turns don't show a request
// for the whole page answered with edits. Kept as written, they never went in, and the next change
// went into the page from before (the review, Dec 3). Else why says what came instead.
// Words alone may be a change's right answer ("it's blue already"), but not a fix's: a play found what
// it's to fix. One that was cut off would be cut off again.
func (g *GenManager) wholePageCame(ctx context.Context, gen *generation, next genEvent, fix bool, lead string) (done bool, why string) {
	reply, thinking, _ := gen.Snapshot()
	if _, page := pageInReply(reply); next.Type != "done" || ctx.Err() != nil || page {
		return true, ""
	}
	if !pageMarkAnyRe.MatchString(reply) {
		return !onlyPageGone(reply) && (!fix || next.DoneReason == "length"), "its answer held no page"
	}
	gen.edit.whole = false
	why = g.putEdits(gen, reply, thinking, next, lead)
	return why == "", why
}

// onlyPageGone says whether a reply says nothing but the line of Chimera's that stands for an older
// copy of the page (pageGone). A reply that was only a page goes to its model as that line in later
// turns, and small models answer with it.
func onlyPageGone(reply string) bool {
	reply = strings.TrimSpace(reply)
	return reply != "" && strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(reply, pageGone, ""), pageGoneLater, "")) == ""
}

// pageAlone is a request for the whole page without the chat before it: the chat's system message,
// if it has one, and its newest message (msgs' last) with the page before its words, unless it's
// among them already (pageNow.line).
func pageAlone(msgs []ChatMessage, page string) []ChatMessage {
	var out []ChatMessage
	for _, m := range msgs[:len(msgs)-1] {
		if m.Role != "system" {
			break
		}
		out = append(out, m)
	}
	last := msgs[len(msgs)-1]
	if !strings.Contains(last.Content, strings.TrimRight(page, "\n")) {
		last.Content = strings.Replace(pageNow{Page: page, Attach: true}.line(), pageNowHead, "The page as it stands now:", 1) + "\n\n" + last.Content
	}
	return append(out, last)
}

var (
	// an edit in another form, its three lines each at the start of a line or after a number, a
	// list mark or a quote mark ("<<<<<<< SEARCH", "=======", ">>>>>>> REPLACE"), with what it finds
	// and what goes there
	otherEditRe = regexp.MustCompile(`(?ms)^[ \t]*(?:(?:\d+[.)]|[-*+>])[ \t]*)*<{4,}[ \t]*[A-Za-z][^\n]*\n(.*?)^[ \t]*(?:(?:\d+[.)]|[-*+>])[ \t]*)*={5,}[ \t]*\n(.*?)^[ \t]*(?:(?:\d+[.)]|[-*+>])[ \t]*)*>{4,}[ \t]*[A-Za-z]`)
	// quote marks at the start of a line
	quoteMarksRe = regexp.MustCompile(`^(?:[ \t]*>)+[ \t]?`)
)

// editBesidePage says whether a reply holds an edit in a form Chimera can't read apart from its
// page, other than one that only shows the change the page holds. A whole page beside such an edit
// isn't written instead of edits: it may be a new page the edit links to, or the page as it was,
// quoted before the change. Taken as the page, the edit was dropped, and the note said the page was
// written whole (Dec 4). A page that is the page sent (base) with the edits' changes put in is the
// changed page, and the edits only show what changed: asking for it again cost a whole page.
func editBesidePage(content, base string) bool {
	content = strings.ReplaceAll(content, "\r\n", "\n")
	page, from, to, ok := pageBlock(content)
	if ok {
		content = content[:from] + content[to:]
	}
	var edits []pageEdit
	for _, m := range otherEditRe.FindAllStringSubmatch(content, -1) {
		e := pageEdit{Find: m[1], Replace: m[2]}
		if strings.HasPrefix(strings.TrimLeft(m[0], " \t"), ">") {
			e = pageEdit{Find: unquoted(m[1]), Replace: unquoted(m[2])}
		}
		if strings.TrimSpace(e.Find+e.Replace) != "" { // not words or art between such lines
			edits = append(edits, e)
		}
	}
	if len(edits) == 0 {
		return false
	}
	if !ok || base == "" {
		return true
	}
	r := editPage(base, edits)
	return len(r.Misses) > 0 || r.Applied == 0 || evenSpaces(r.Page) != evenSpaces(page)
}

// unquoted is lines without the quote marks they begin with.
func unquoted(s string) string {
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		lines[i] = quoteMarksRe.ReplaceAllString(l, "")
	}
	return strings.Join(lines, "\n")
}

// putEdits puts a reply's edits into the page its request was sent, all or none, and shows the
// reply as its words with the whole page, the note on them after lead; or says why they don't
// go in, and leaves the reply as it is.
func (g *GenManager) putEdits(gen *generation, content, thinking string, final genEvent, lead string) string {
	job := gen.edit
	content = evenMarks(content) // as its model sees them again later on
	edits, bad := parsePageEdits(content)
	var why string
	switch {
	case job.others:
		// The message isn't read, and nothing in edits names their page: a change typed about
		// snake.html, after one to tetris.html, went into tetris (Dec 4).
		why = "the chat has another page, and nothing says which page they're for"
	case final.DoneReason == "length":
		why = "it stopped before its edits were finished"
	case bad != "":
		why = bad
	case len(edits) == 0:
		why = "it gave no edits"
	}
	var r pageEdited
	if why == "" {
		if r = editPage(job.base, edits); len(r.Misses) > 0 {
			why = strings.Join(r.Misses, "; ")
		} else if r.Applied == 0 {
			why = "its edits change nothing"
			if job.has = r.There > 0; job.has {
				why = "what they ask for is on the page already"
			}
		}
	}
	if why != "" {
		return why
	}
	job.edits = content
	gen.emit(genEvent{Type: "replay", Content: editedReply(content, r.Page, job.label), Thinking: thinking, Edits: content, EditsFailed: job.failed})
	there := ""
	if r.There > 0 {
		there = fmt.Sprintf(" (what %d more asked for was there already)", r.There)
	}
	note := fmt.Sprintf("%sChimera put its %s into the page%s, shown whole below: %s tokens instead of the whole page again (about %s).",
		lead, plural(r.Applied, "edit"), there, fmtNum(final.Tokens), fmtK(estimateTokens(job.base)))
	if len(r.Removed) > 0 {
		var q []string
		for i, t := range r.Removed {
			if i == 4 {
				q = append(q, "…")
				break
			}
			q = append(q, "“"+clipped(t)+"”")
		}
		note += " Its edits took these words off the page: " + strings.Join(q, ", ") + "."
	}
	gen.addNote(note)
	log.Printf("chat %s: %d edits went into the page (%d found by a forgiving step, %d changed nothing)", gen.sessionID, r.Applied, r.Eased, r.Same)
	return ""
}

// prompt sends a chat's request to its model, here or through the network. While a step
// through the network writes it, Stop goes to that step; once it's done, to what Chimera does
// with the reply (its edits, the play of its page, things it asked for). After the whole page
// asked for, Stop went to that finished step, which the hub answers all the same, and the play
// ran on (the review, Dec 3). Stop sent to the step as it finished stops them too.
func (g *GenManager) prompt(ctx context.Context, gen *generation, req chatReq, sreq submitReq) genEvent {
	return g.promptOn(ctx, gen, sreq, req.Offline || req.Here && req.Model != "", gen.emit)
}

// promptOn is prompt with where it runs given (local: here, else through the network) and the
// emit its events go to (a reply's pictures watcher, web_pictures.go; a pick-up's own, pickup.go).
func (g *GenManager) promptOn(ctx context.Context, gen *generation, sreq submitReq, local bool, emit func(genEvent)) genEvent {
	sreq.Led = gen.led // for a run's step, and for whatever is asked about its reply afterwards
	if local {
		return g.app.runLocalPrompt(ctx, sreq, "", emit)
	}
	stoppedBefore := false // Stop before the step: it went to what ran then
	final := g.app.runPrompt(ctx, sreq, emit, func(id string) {
		gen.mu.Lock()
		gen.stepID, stoppedBefore = id, gen.cancelled
		gen.mu.Unlock()
	})
	gen.mu.Lock()
	sent := gen.stepID != "" && gen.cancelled && !stoppedBefore // Stop went to the step
	gen.stepID = ""
	stop := gen.cancelFn
	gen.mu.Unlock()
	if sent && stop != nil {
		stop()
	}
	return final
}
