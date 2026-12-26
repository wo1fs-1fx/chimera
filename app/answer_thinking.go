package main

// A model that thinks on in its answer. Thinking ends with a mark, </think>, which Ollama takes out. But now and then a
// model has begun its answer already, thinks again, and writes the mark into it: 10 of 3,362 replies here, most of them
// small models'. What stands before the mark is thinking then, and the answer comes after it. A page that began right
// behind one ("Let me code this now.</think>```html") wasn't even seen as a page, nor played (Dec 26 2026).

import (
	"regexp"
	"strings"
)

const thinkEnd = "</think>"

// thinkEndRe is the mark where a model really ends its thinking: at a line's end, or right before a block of code or an
// edit. Not one that's spoken of ("the </think> tag").
var thinkEndRe = regexp.MustCompile("</think>[ \\t]*(?:\\r?\\n|$|```|~~~|<<<<<<)")

// answerAfterThinking parts a finished text at the last such mark. false when there's none, or it stands in code, or the
// text speaks of the marks (it has the opening one too, other than as its first word).
func answerAfterThinking(s string) (thought, answer string, is bool) {
	marks := thinkEndRe.FindAllStringIndex(s, -1)
	if marks == nil {
		return "", s, false
	}
	at := marks[len(marks)-1][0]
	const here = "\uE000"
	if !strings.Contains(strings.Join(replyProse(s[:at]+here+s[at:]), "\n"), here) {
		return "", s, false
	}
	opened := strings.TrimPrefix(strings.TrimSpace(s), "<think>")
	if strings.Contains(opened, "<think>") {
		return "", s, false
	}
	before, after := strings.TrimSpace(strings.ReplaceAll(strings.TrimPrefix(strings.TrimSpace(s[:at]), "<think>"), thinkEnd, "")), strings.TrimSpace(s[at+len(thinkEnd):])
	if after == "" { // it said nothing more: what it had said is all there is
		return "", before, true
	}
	return before, after, true
}
